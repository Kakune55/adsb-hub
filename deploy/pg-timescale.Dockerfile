FROM docker.io/library/postgres:18.7
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       "postgresql-18=$(dpkg-query -W -f='${Version}' postgresql-18)" \
       postgresql-18-postgis-3 postgresql-18-pgvector \
    && rm -rf /var/lib/apt/lists/*
COPY extension.deb loader.deb /tmp/
RUN dpkg-deb -x /tmp/extension.deb / && dpkg-deb -x /tmp/loader.deb / \
    && rm /tmp/extension.deb /tmp/loader.deb
