FROM ubuntu:24.04
COPY install.sh /tmp/install.sh
# The folder with the repository belongs to the person outside, on Linux mostly number 1000. The image has a user with
# that number already, and while there is one, editors cannot give it to dev.
RUN sh /tmp/install.sh && rm /tmp/install.sh \
 && apt-get install -y --no-install-recommends sudo \
 && userdel --remove ubuntu \
 && useradd --uid 1000 --create-home --shell /bin/bash dev \
 && echo "dev ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/dev \
 && git config --system --add safe.directory '*'
USER dev
