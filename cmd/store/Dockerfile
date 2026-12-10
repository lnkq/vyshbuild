FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/store ./cmd/store
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/service ./cmd/store

FROM scratch
COPY --from=build /out/service /service
ENTRYPOINT ["/service"]
