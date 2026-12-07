FROM golang:1.27.3 AS build
ARG TAG=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=${TAG}" -o /out/jobseeker ./cmd/jobseeker

# Upwork lets this headless browser through its bot check; Debian's chromium package is blocked.
FROM chromedp/headless-shell:159.0.8154.59
ARG UID=1000
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid ${UID} --create-home --home-dir /home/jobseeker --shell /usr/sbin/nologin jobseeker \
 && install -d -m 0700 -o jobseeker -g jobseeker /data
COPY --from=build /out/jobseeker /usr/local/bin/jobseeker
USER jobseeker
ENV JOBSEEKER_HTTP_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/jobseeker"]
CMD ["serve"]
