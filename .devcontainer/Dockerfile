FROM ubuntu:24.04
COPY install.sh /tmp/install.sh
RUN sh /tmp/install.sh && rm /tmp/install.sh \
 && apt-get install -y --no-install-recommends sudo \
 && useradd --create-home --shell /bin/bash dev \
 && echo "dev ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/dev
USER dev
