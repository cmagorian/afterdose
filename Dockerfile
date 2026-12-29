# Web client

FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Go binary, static. The SQLite driver is pure Go, so CGO stays off.

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /overlay ./cmd/overlay
RUN mkdir /data

# Runtime. distroless nonroot runs as uid 65532.

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /overlay /overlay
COPY --from=build --chown=65532:65532 /data /data
WORKDIR /data
ENV ADDR=:8080 \
    DATABASE_URL=sqlite:/data/overlay.db
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/overlay"]
CMD ["serve"]
