# Web server image for the Site Archiving Toolkit.
#
# The toolkit builds this image automatically from files embedded in its
# binary. Caddy serves the archives the app tells it to (and nothing else),
# and fcgiwrap runs zip-archive so each archive can be downloaded as a zip
# file that is made while it downloads.

ARG CADDY_IMAGE=caddy:2-alpine
FROM ${CADDY_IMAGE}

RUN apk add --no-cache fcgiwrap zip

COPY entrypoint.sh /usr/local/bin/site-archiving-toolkit-server
COPY zip-archive.sh /usr/local/bin/zip-archive
RUN chmod 755 /usr/local/bin/site-archiving-toolkit-server /usr/local/bin/zip-archive

ENTRYPOINT ["site-archiving-toolkit-server"]
