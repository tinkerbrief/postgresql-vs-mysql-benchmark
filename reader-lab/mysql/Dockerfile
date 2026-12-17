FROM debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

ARG MYSQL_VERSION=9.7.4.1-1debian13
ENV DEBIAN_FRONTEND=noninteractive

RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl gnupg; \
    curl -fsSL https://repo.mysql.com/RPM-GPG-KEY-mysql-2025 -o /tmp/mysql-release-key.asc; \
    fingerprint="$(gpg --show-keys --with-colons /tmp/mysql-release-key.asc | awk -F: '$1 == "fpr" {print $10; exit}')"; \
    test "$fingerprint" = BCA43417C3B485DD128EC6D4B7B3B788A8D3785C; \
    install -d -m 0755 /etc/apt/keyrings; \
    gpg --dearmor --output /etc/apt/keyrings/mysql.gpg /tmp/mysql-release-key.asc; \
    printf '%s\n' 'deb [arch=amd64 signed-by=/etc/apt/keyrings/mysql.gpg] https://repo.mysql.com/apt/debian/ trixie mysql-9.7-lts' > /etc/apt/sources.list.d/mysql.list; \
    printf '%s\n' 'exit 101' > /usr/sbin/policy-rc.d; \
    chmod 0755 /usr/sbin/policy-rc.d; \
    apt-get update; \
    apt-get install -y --no-install-recommends "mysql-community-server=${MYSQL_VERSION}"; \
    rm -rf /var/lib/mysql; \
    install -d -o mysql -g mysql -m 0750 /var/lib/mysql; \
    test ! -e /var/lib/mysql/mysql; \
    rm -f /usr/sbin/policy-rc.d /tmp/mysql-release-key.asc /etc/apt/sources.list.d/mysql.list /etc/apt/keyrings/mysql.gpg; \
    apt-get purge -y --auto-remove curl gnupg; \
    rm -rf /var/lib/apt/lists/* /var/cache/apt/archives/* /root/.gnupg

COPY entrypoint.sh /usr/local/bin/art015-mysql-entrypoint
RUN chmod 0755 /usr/local/bin/art015-mysql-entrypoint && install -d -o mysql -g mysql /run/mysqld

VOLUME ["/var/lib/mysql"]
EXPOSE 3306
ENTRYPOINT ["/usr/local/bin/art015-mysql-entrypoint"]
CMD ["--bind-address=0.0.0.0", "--port=3306", "--transaction-isolation=READ-COMMITTED", "--innodb-flush-log-at-trx-commit=1", "--innodb-doublewrite=ON", "--container-aware=ON", "--innodb-numa-interleave=OFF", "--max-connections=40"]
