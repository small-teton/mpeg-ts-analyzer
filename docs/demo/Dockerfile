FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868

RUN apk add --no-cache \
    bash \
    font-dejavu \
    imagemagick

WORKDIR /workspace

ENTRYPOINT ["./docs/demo/render.sh"]
