FROM postgres:17-alpine
COPY --chmod=0755 talon /usr/local/bin/talon
COPY ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --chown=10001:10001 volume/ /data/
COPY licenses/ /usr/share/doc/talon/
USER 10001:10001
WORKDIR /data
EXPOSE 18760
ENTRYPOINT ["/usr/local/bin/talon"]
CMD []
STOPSIGNAL SIGTERM
