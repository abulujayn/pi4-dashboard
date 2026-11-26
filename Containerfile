FROM docker.io/library/golang:1.25-alpine AS build
WORKDIR /src
COPY *.go go.mod ./
RUN gofmt -w *.go && go test ./... && CGO_ENABLED=0 go build -trimpath -o /panel .
FROM scratch
COPY --from=build /panel /panel
ENTRYPOINT ["/panel"]
