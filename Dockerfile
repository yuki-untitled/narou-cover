# syntax=docker/dockerfile:1
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /narou-cover .

# 証明書だけを含む最小のイメージ（シェルも無い）
FROM gcr.io/distroless/static-debian12
COPY --from=build /narou-cover /narou-cover
USER 1000:1000
EXPOSE 8080
ENTRYPOINT ["/narou-cover"]
