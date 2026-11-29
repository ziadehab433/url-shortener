# Url shortener

a simple url shortener. give it a long url and it sends back a short one that redirects to it.
short urls expire after 2 days

## Go version
- this project was built with Go 1.27.4

## Installation & running
```bash
git clone https://github.com/ziadehab433/url-shortener.git
cd url-shortener
go run main.go
```

## Usage
```bash
curl -X POST localhost:8080/shorten \
  -d '{"url": "https://example.com/some/very/long/path"}'
```