# 新しい部屋(world/)のイメージ。前の部屋(repo 直下の Dockerfile)とは別に焼く。
#
#   docker build -t loka-world world/
#   docker run -p 8790:8790 -v loka-world-data:/data \
#     -e WORLD_PUBLIC_URL=https://example.org -e WORLD_PASSPHRASE=... loka-world
#
# 部屋と記録は /data に住む。前の部屋の /data とは、別の場所を渡すこと。
# 引っ越しの道具 world-migrate も同じイメージに入っている(docs/cutover.md)。

# sara の頁を動かす本体。sara の前段と評価器を、ここで C にして焼く(生成した C は置かない)。
# 版はコミットで固定する。上げるときは、この二行を変える。
FROM alpine:3.22 AS pagehost
ARG COTTA=21668970b87c2759d00700e67477f7b994fde7a5
ARG SARALIB=5309ccc49195565ba1776070074557de73655049
RUN apk add --no-cache ocaml dune gcc musl-dev git
RUN for r in cotta:$COTTA saralib-std:$SARALIB; do \
      git init -q /dep/${r%:*} \
      && git -C /dep/${r%:*} fetch -q --depth 1 https://github.com/sara-panna/${r%:*} ${r#*:} \
      && git -C /dep/${r%:*} checkout -q FETCH_HEAD || exit 1; \
    done \
    && cd /dep/cotta && dune build sara2c/sara2c.exe
COPY pagehost /src/pagehost
RUN SARALIB=/dep/saralib-std SARA2C=/dep/cotta/_build/default/sara2c/sara2c.exe sh /src/pagehost/gen.sh \
    && cc -std=c2x -O2 -static -s -o /out-pagehost /src/pagehost/pagehost.c

# 試験で使うために、本体だけを取り出す口
FROM scratch AS pagehost-bin
COPY --from=pagehost /out-pagehost /pagehost

FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/world ./cmd/world \
    && CGO_ENABLED=0 go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/world-migrate ./cmd/world-migrate \
    && CGO_ENABLED=0 go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/world-room ./cmd/world-room \
    && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12
COPY --from=pagehost /out-pagehost /usr/local/bin/pagehost
COPY --from=build /out/world /usr/local/bin/world
COPY --from=build /out/world-migrate /usr/local/bin/world-migrate
COPY --from=build /out/world-room /usr/local/bin/world-room
COPY --from=build --chown=1000:1000 /out/data /data

ENV WORLD_TRANSPORT=http \
    WORLD_HOST=0.0.0.0 \
    WORLD_PORT=8790 \
    WORLD_DATA=/data

VOLUME ["/data"]
EXPOSE 8790
# 前の部屋と同じ uid 1000。データ置き場は ssh 先で chown 1000:1000 しておく。
USER 1000:1000
ENTRYPOINT ["/usr/local/bin/world"]
