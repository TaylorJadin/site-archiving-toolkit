# Crawler image for the Site Archiving Toolkit.
#
# The toolkit builds this image automatically from files embedded in its
# binary. It adds the toolkit's queue runner to Browsertrix Crawler so a single
# container can work through every queued site.

ARG BROWSERTRIX_IMAGE=webrecorder/browsertrix-crawler:latest
FROM ${BROWSERTRIX_IMAGE}

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends zip wget ca-certificates \
 && rm -rf /var/lib/apt/lists/*

COPY runner.sh /usr/local/bin/site-archiving-toolkit-runner
COPY index.html redirect.php /opt/site-archiving-toolkit/
COPY htaccess /opt/site-archiving-toolkit/.htaccess
RUN chmod 755 /usr/local/bin/site-archiving-toolkit-runner

# Browsertrix's entrypoint switches to the user that owns /crawls before
# running the command, so files written to the host belong to the host user.
CMD ["site-archiving-toolkit-runner"]
