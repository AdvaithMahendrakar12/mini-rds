# Build stage: compile a static binary (no C dependencies, so it runs anywhere).
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/minirds ./cmd/minirds

# Run stage: a minimal image with no shell, running as a non-root user.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/minirds /minirds
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/minirds", "-addr", ":8080", "-data", "/data"]
