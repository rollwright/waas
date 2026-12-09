# The waas-ui image: the frontend built, embedded in the Go binary, on
# distroless. Built from the repository's root: make image-ui.

FROM node:22-alpine AS frontend
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY ui/ ./
RUN mkdir -p ../internal/ui/web/dist && npm run build

FROM golang:1.25-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=frontend /src/internal/ui/web/dist/ internal/ui/web/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o /waas-ui ./cmd/waas-ui

FROM gcr.io/distroless/static-debian12:nonroot
# Links the package on ghcr.io to the repository, so the release workflow's
# token may push it.
LABEL org.opencontainers.image.source=https://github.com/rollwright/waas
LABEL org.opencontainers.image.description="The WaaS UI: every delivery on record"
LABEL org.opencontainers.image.licenses=Apache-2.0
COPY --from=build /waas-ui /waas-ui
EXPOSE 8080
ENTRYPOINT ["/waas-ui"]
