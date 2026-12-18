FROM golang:1.23.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /logops ./cmd/logops

FROM alpine:3.22
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /logops /usr/local/bin/logops
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/logops"]
