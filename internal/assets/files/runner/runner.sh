#!/usr/bin/env bash
#
# Site Archiving Toolkit queue runner.
#
# Runs inside the toolkit's crawler container and works through the crawl jobs
# that the site-archiving-toolkit app writes to the queue folder:
#
#   /toolkit/queue/*.job   pending jobs (shell variables written by the app)
#   /toolkit/current/      state of the crawl in progress, read by the app
#   /toolkit/history.log   one line per finished job
#   /crawls/               finished and in-progress crawls
#
# The container exits once the queue has stayed empty for a few seconds, so
# crawls keep going after the app (or the terminal) is closed.

set -uo pipefail
export LC_ALL=C

QUEUE=/toolkit/queue
CURRENT=/toolkit/current
HISTORY=/toolkit/history.log
TEMPLATES=/opt/site-archiving-toolkit
CRAWLS=/crawls
REPLAY_CDN=https://cdn.jsdelivr.net/npm/replaywebpage

# Crawl folders are named <time>-<site>: the time the crawl started, in
# seconds since 1970, and the site's JOB_NAME, with an INCOMPLETE- prefix while
# the crawl is running or if it failed. Each holds the address that was crawled
# in URL_FILE. Earlier versions named them <date>T<time>-<site>, or briefly
# just <time>.
CRAWL_DIR_PATTERN='^(INCOMPLETE-)?[0-9]{9,}(-(.+))?$'
OLD_CRAWL_DIR_PATTERN='^(INCOMPLETE-)?[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{6}-(.+)$'
URL_FILE=.crawl-url

log() {
	printf '[%s] %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"
}

# set_status <status>: tell the app what the crawl is doing.
set_status() {
	printf '%s\n' "$1" > "$CURRENT/status"
}

record_history() {
	printf '%s\t%s\t%s\t%s\n' "$(date '+%Y-%m-%dT%H:%M:%S%z')" "$1" "$JOB_URL" "$2" >> "$HISTORY"
}

fix_permissions() {
	find "$1" -type d -exec chmod 755 {} +
	find "$1" -type f -exec chmod 644 {} +
}

# Escape text for the replacement side of a sed s||| command.
sed_escape() {
	printf '%s' "$1" | sed -e 's/[\\|&]/\\&/g'
}

html_escape() {
	printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/"/\&quot;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'
}

# Defaults for every job variable, in case a job was queued by an older version
# of the app that didn't write all of them.
reset_job() {
	JOB_URL=""
	JOB_NAME=""
	REDIRECT_TEMPLATE=false
	SKIP_EXISTING_CRAWLS=false
	BROWSERTRIX_ARGS=(--workers 4 --text)
}

# crawl_site makes the web archive: the crawl folder ends up with the crawl's
# log, the WACZ file, an index.html that shows it with ReplayWeb.page and the
# replay folder that holds ReplayWeb.page. It returns 0 if the crawl finished
# cleanly, 1 if there's no archive, and 2 if there is an archive but the
# crawler reported errors.
crawl_site() {
	local out="$crawl_dir"
	# Browsertrix writes its WARC files inside the container, which is much
	# faster than a bind mount on macOS and Windows. Only the WACZ is kept.
	local work="/tmp/browsertrix-$now"
	local wacz="$work/collections/archive/archive.wacz"
	local file_name="$JOB_NAME-$now"
	local rc
	mkdir -p "$out" "$work"
	set_status crawling
	# Browsertrix keeps crawl state in a Redis server that outlives the crawl.
	# A unique crawl ID stops the next site in the queue from picking up this
	# site's state and exiting straight away.
	crawl --url "$JOB_URL" --generateWACZ --collection archive --cwd "$work" \
		--crawlId "$crawl_id" --statsFilename "$CURRENT/browsertrix-stats.json" \
		"${BROWSERTRIX_ARGS[@]}" > "$out/webrecorder.log" 2>&1
	rc=$?
	# Don't let state from every crawl in a long queue build up.
	pkill -x redis-server 2>/dev/null
	rm -f /tmp/dump.rdb

	if [ ! -f "$wacz" ]; then
		rm -rf "$work"
		log "Browsertrix Crawler exited with code $rc and didn't make an archive" >> "$out/webrecorder.log"
		return 1
	fi

	set_status saving
	mv "$wacz" "$out/$file_name.wacz"
	rm -rf "$work"

	# ReplayWeb.page lets the archive be viewed from any web server.
	mkdir -p "$out/replay"
	if ! wget -q -O "$out/replay/ui.js" "$REPLAY_CDN/ui.js" || ! wget -q -O "$out/replay/sw.js" "$REPLAY_CDN/sw.js"; then
		log "Warning: couldn't download ReplayWeb.page from $REPLAY_CDN" >> "$out/webrecorder.log"
	fi

	sed -e "s|CRAWL_URL|$(sed_escape "$(html_escape "$JOB_URL")")|g" \
		-e "s|FILE_NAME|$(sed_escape "$(html_escape "$file_name")")|g" \
		"$TEMPLATES/index.html" > "$out/index.html"

	if [ "$REDIRECT_TEMPLATE" = true ]; then
		local php_url
		php_url=$(printf '%s' "$JOB_URL" | sed -e "s/[\\\\']/\\\\&/g")
		sed -e "s|CRAWL_URL|$(sed_escape "$php_url")|g" "$TEMPLATES/redirect.php" > "$out/redirect.php"
		cp "$TEMPLATES/.htaccess" "$out/.htaccess"
	fi

	fix_permissions "$out"

	[ "$rc" -eq 0 ] || return 2
}

# site_key <url>: the address without http:// or https://, or a slash at the
# end, so two ways of writing the same address match.
site_key() {
	local s=${1#http://}
	s=${s#https://}
	printf '%s' "${s%/}"
}

# Returns success (and prints the folder name) if a completed crawl of this
# site already exists. Incomplete crawls of the site are removed.
find_existing_crawl() {
	local dir base incomplete name found="" want
	want=$(site_key "$JOB_URL")
	for dir in "$CRAWLS"/*/; do
		[ -d "$dir" ] || continue
		base=$(basename "$dir")
		if [[ $base =~ $CRAWL_DIR_PATTERN ]]; then
			incomplete=${BASH_REMATCH[1]}
			name=${BASH_REMATCH[3]}
		elif [[ $base =~ $OLD_CRAWL_DIR_PATTERN ]]; then
			incomplete=${BASH_REMATCH[1]}
			name=${BASH_REMATCH[2]}
		else
			continue
		fi
		# The address in URL_FILE is exact; the name in the folder is only
		# what's left of it after making it safe for a folder name.
		if [ -f "$dir$URL_FILE" ]; then
			[ "$(site_key "$(head -n 1 "$dir$URL_FILE")")" = "$want" ] || continue
		else
			[ -n "$name" ] && [ "$name" = "$JOB_NAME" ] || continue
		fi
		if [ -n "$incomplete" ]; then
			log "Removing incomplete crawl $base" >&2
			rm -rf "$dir" || log "Couldn't remove $base" >&2
		else
			found=$base
		fi
	done
	[ -n "$found" ] && printf '%s\n' "$found"
}

run_job() {
	local job_file=$1
	local existing result rc attempt

	rm -rf "$CURRENT"
	mkdir -p "$CURRENT"
	mv "$job_file" "$CURRENT/job" || return 0

	reset_job
	# shellcheck source=/dev/null
	source "$CURRENT/job"

	if [ -z "$JOB_URL" ] || [ -z "$JOB_NAME" ]; then
		log "Skipping a job with no URL ($(basename "$job_file"))"
		return 0
	fi

	if [ "$SKIP_EXISTING_CRAWLS" = true ] && existing=$(find_existing_crawl); then
		log "Skipping $JOB_URL: already crawled in $existing"
		record_history skipped "$existing"
		return 0
	fi

	now=$(date +%s)
	# A crawl of the same site that fails straight away can leave a folder
	# named after this second already.
	while [ -e "$CRAWLS/$now-$JOB_NAME" ] || [ -e "$CRAWLS/INCOMPLETE-$now-$JOB_NAME" ]; do
		now=$((now + 1))
	done
	crawl_id="$now-$JOB_NAME"
	crawl_dir="$CRAWLS/INCOMPLETE-$crawl_id"
	mkdir -p "$crawl_dir"
	printf '%s\n' "$JOB_URL" > "$crawl_dir/$URL_FILE"
	printf '%s\n' "$crawl_id" > "$CURRENT/id"
	date +%s > "$CURRENT/started"
	set_status starting
	log "Crawling $JOB_URL into $(basename "$crawl_dir")"

	crawl_site
	rc=$?

	if [ "$rc" -eq 1 ]; then
		result=failed
		log "Crawl of $JOB_URL failed, see the log in $(basename "$crawl_dir")"
		record_history "$result" "INCOMPLETE-$crawl_id"
	else
		result=complete
		[ "$rc" -eq 2 ] && result="finished with errors"
		# Retry the rename: on Windows an open file handle can briefly block it.
		for attempt in 1 2 3 4 5 6 7 8 9 10; do
			mv "$crawl_dir" "$CRAWLS/$crawl_id" 2>/dev/null && break
			sleep 1
		done
		log "Crawl of $JOB_URL $result"
		record_history "$result" "$crawl_id"
	fi

	rm -rf "$CURRENT"
}

mkdir -p "$QUEUE"
rm -rf "$CURRENT"

idle=0
while :; do
	job=""
	for file in "$QUEUE"/*.job; do
		if [ -e "$file" ]; then
			job=$file
			break
		fi
	done

	if [ -z "$job" ]; then
		# Wait a moment in case more sites are being queued, then finish.
		idle=$((idle + 1))
		[ "$idle" -gt 5 ] && break
		sleep 1
		continue
	fi

	idle=0
	run_job "$job"
done

log "The queue is empty, all done."
