FROM node:24-bookworm-slim AS ui
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM golang:1.27.5-alpine AS api
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/desk ./cmd/desk

FROM alpine:3.24
RUN apk add --no-cache ca-certificates \
    && adduser -D -H -u 10001 desk
WORKDIR /app
COPY --from=api /out/desk /app/desk
COPY --from=ui /app/dist /app/public
USER 10001
EXPOSE 8080
ENTRYPOINT ["/app/desk"]
CMD ["serve"]
