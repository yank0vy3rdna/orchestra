# Orchestra server: Go binary with the statically exported UI embedded.
FROM node:22-alpine AS ui
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=ui /src/frontend/out/ ./internal/web/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /orchestra ./cmd/orchestra

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata
COPY --from=server /orchestra /usr/local/bin/orchestra
ENV ORCHESTRA_DATA_DIR=/data ORCHESTRA_LISTEN=:8080
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/orchestra"]
