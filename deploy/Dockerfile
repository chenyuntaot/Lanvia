FROM public.ecr.aws/docker/library/caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0 AS caddy
FROM scratch
COPY --from=caddy /usr/bin/caddy /usr/bin/caddy
COPY --from=caddy /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY Caddy-LICENSE /usr/share/doc/caddy/LICENSE
COPY lanvia-server /usr/local/bin/lanvia-server
COPY Caddyfile /etc/caddy/Caddyfile
COPY downloads/ /usr/share/lanvia/downloads/
ENV ABILO_DATA_DIR=/data \
    ABILO_ADMIN_PASSWORD_FILE=/run/secrets/lanvia-admin \
    XDG_DATA_HOME=/certificates \
    XDG_CONFIG_HOME=/certificates
EXPOSE 8081/tcp 8082/tcp 8443/tcp 3478/udp
ENTRYPOINT ["/usr/local/bin/lanvia-server"]
CMD ["container"]
