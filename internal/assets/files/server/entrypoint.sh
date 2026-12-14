#!/bin/sh
#
# Starts the toolkit's web server: fcgiwrap in the background for zip
# downloads, and Caddy with the configuration the app writes to
# /etc/site-archiving-toolkit/caddy.json. The app reloads Caddy whenever it
# changes that file.

mkdir -p /run/fcgiwrap

# Keep fcgiwrap running, so a crash only breaks zip downloads for a moment.
(
	while :; do
		rm -f /run/fcgiwrap/fcgiwrap.sock
		fcgiwrap -c 4 -s unix:/run/fcgiwrap/fcgiwrap.sock
		sleep 1
	done
) &

exec caddy run --config /etc/site-archiving-toolkit/caddy.json
