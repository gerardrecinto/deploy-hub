FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/hubd ./cmd/hubd

# hubd shells out to git, so the runtime image needs it.
FROM alpine:3.20
RUN apk add --no-cache git ca-certificates && adduser -D -u 10001 hub
COPY --from=build /out/hubd /usr/local/bin/hubd
USER 10001
EXPOSE 8088
ENTRYPOINT ["hubd"]
