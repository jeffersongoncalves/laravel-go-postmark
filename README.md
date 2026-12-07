![Laravel Go Postmark](banners/laravel-go-postmark.png)

# Laravel Go Postmark

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-postmark?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-postmark/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-postmark/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-postmark/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-postmark?style=flat-square)](LICENSE.md)

Postmark API client for [Laravel for Go](https://go.laravel.com): sending (single, template, batch), templates, bounces, messages, outbound stats and suppressions.

Go port of [jeffersongoncalves/laravel-postmark](https://github.com/jeffersongoncalves/laravel-postmark). A refused call is a `*postmark.APIError` with Postmark's `ErrorCode` and `Message`; a missing argument is one of the `postmark.ErrNo*` errors and sends nothing.

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-postmark
```

```go
import postmark "github.com/jeffersongoncalves/laravel-go-postmark"

laravel.Options{
	Packages: []laravel.Package{postmark.New()},
}
```

## Configuration

| Env | Default | Meaning |
|---|---|---|
| `POSTMARK_TOKEN` | | Server token |
| `POSTMARK_API_URL` | `https://api.postmarkapp.com` | |
| `POSTMARK_MESSAGE_STREAM` | `outbound` | Default stream for sends and suppressions |
| `POSTMARK_DEFAULT_COUNT` | `50` | Page size of list calls (`count` 0) |

## Usage

```go
pm := postmark.From(r)

// htmlBody / textBody: "" = absent, at least one required. Options add or override fields.
pm.SendEmail(r, "app@x.test", []string{"user@x.test"}, "Hi", "", "Hello", postmark.M{"Tag": "welcome"})
// Template: a numeric id or an alias
pm.SendEmailWithTemplate(r, "app@x.test", []string{"user@x.test"}, "welcome", postmark.M{"name": "Ana"}, nil)
pm.SendBatch(r, []postmark.M{{"From": "app@x.test", "To": "a@x.test", "Subject": "Hi", "TextBody": "Hello"}})

pm.Templates().List(r, 0, 0, "Standard")
pm.Templates().Update(r, "42", postmark.M{"Subject": "New"})
pm.Bounces().List(r, url.Values{"type": {"HardBounce"}}, 0, 0)
pm.Bounces().Activate(r, 123)
pm.Messages().Outbound(r, url.Values{"recipient": {"a@x.test"}}, 0, 0)
pm.Stats().Opens(r, "welcome", "2026-11-01", "") // "" = left out
pm.Suppressions().Create(r, []string{"a@x.test"}, "") // "" = the configured stream
```

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
