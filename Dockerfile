# --- build -------------------------------------------------------------------
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.* VERSION ./
RUN go mod download
COPY *.go CHANGELOG.md invites-openapi.yaml openapi.yaml ./
COPY internal ./internal
COPY templates ./templates
COPY assets ./assets
ARG BUILD=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.build=${BUILD}" -o /centraliza .

# --- runtime -----------------------------------------------------------------
# distroless static: no shell, ca-certs and a nonroot user.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /centraliza /centraliza
USER 65532:65532
# Local accounts (and the SQLite file when CENTRALIZA_DB is not set): mount a volume here.
ENV CENTRALIZA_DATA_DIR=/data
EXPOSE 8080
# -healthcheck follows CENTRALIZA_LISTEN, so changing the port keeps the check right.
HEALTHCHECK --interval=30s --timeout=3s --retries=3 CMD ["/centraliza", "-healthcheck"]
ENTRYPOINT ["/centraliza"]
