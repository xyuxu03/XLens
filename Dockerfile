FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY vendor/ vendor/
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/xlens ./cmd/xlens

FROM alpine:3.20
RUN adduser -D -u 10001 xlens && apk add --no-cache ca-certificates tzdata
COPY --from=build /out/xlens /usr/local/bin/xlens
USER xlens
EXPOSE 8080
ENTRYPOINT ["xlens"]
CMD ["serve"]
