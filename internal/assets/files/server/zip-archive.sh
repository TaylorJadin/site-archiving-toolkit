#!/bin/sh
#
# CGI script that sends a crawl's archive as a zip file, made while it
# downloads. Caddy sets ARCHIVE_DIR and ZIP_NAME for each archive it serves,
# so nothing here comes from the request itself.

if [ -z "$ARCHIVE_DIR" ] || ! cd "$ARCHIVE_DIR" 2>/dev/null; then
	printf 'Status: 404 Not Found\r\nContent-Type: text/plain\r\n\r\nNot found\n'
	exit 0
fi

printf 'Content-Type: application/zip\r\n'
printf 'Content-Disposition: attachment; filename="%s"\r\n' "$ZIP_NAME"
printf 'Cache-Control: no-store\r\n\r\n'
[ "$REQUEST_METHOD" = HEAD ] && exit 0

# Web archives are already compressed, so they are stored as they are. Zip
# files that earlier versions of the toolkit made of the archive, and the file
# that notes which address was crawled, are left out.
exec zip -q -r -n .wacz:.zip:.gz - . -x 'webrecorder-*.zip' '.crawl-url'
