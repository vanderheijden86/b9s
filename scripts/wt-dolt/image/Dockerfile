# syntax=docker/dockerfile:1.7
# Dolt server plus the bd release that seeds it. The fixture is not baked in:
# it arrives as a ConfigMap, so a refreshed snapshot needs no new image.
FROM alpine:3.22@sha256:5291449c3df73caf6ed85e649dec1b9e818b39a5d8c871e97afc13e9cd5e8fa8 AS bd
ADD --checksum=sha256:2f92b904ecf35b607e44dc5c39229173af69c54f1183e8d709f1773540cdcf3b \
    https://github.com/gastownhall/beads/releases/download/v1.3.0/beads_1.3.0_linux_amd64.tar.gz /bd.tar.gz
RUN mkdir /out && tar -xzf /bd.tar.gz -C /out bd

FROM dolthub/dolt-sql-server:2.8.3@sha256:b0ecf9ebd99da7a2f8aff0fafa2dedfc815fc2bbb308bf41dfc7c14e86ece6ed
COPY --from=bd /out/bd /usr/local/bin/bd
COPY wt-dolt-server /usr/local/bin/wt-dolt-server
RUN chmod 0755 /usr/local/bin/bd /usr/local/bin/wt-dolt-server \
    && bd version \
    && dolt version
EXPOSE 3306
ENTRYPOINT ["tini", "--", "/usr/local/bin/wt-dolt-server"]
