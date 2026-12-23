// Package webfetch makes the bounded GET requests Blueline sends to fixed
// public services and to addresses taken from pages: fonts, icons, images and
// picture search.
package webfetch

import (
	"context"
	"errors"
	"fmt"

	"github.com/auron-labs/mygo/framework/httpclient"
	"github.com/go-resty/resty/v2"
)

// ErrTooLarge is a response body over the caller's limit.
var ErrTooLarge = errors.New("response too large")

// Response is a successful response's body and declared media type.
type Response struct {
	Body        []byte
	ContentType string
}

var client = func() *httpclient.Client {
	c, err := httpclient.New(httpclient.Options{})
	if err != nil {
		panic(err) // only invalid options fail
	}
	return c
}()

// Get fetches rawURL, reading at most limit bytes of the body. A body over
// the limit is ErrTooLarge, and an unsuccessful status is an
// *httpclient.ResponseError, whose code Status reads. operation names the
// request in logs.
func Get(ctx context.Context, operation, rawURL string, limit int, header map[string]string) (Response, error) {
	resp, err := client.Request(ctx, operation).SetHeaders(header).SetResponseBodyLimit(limit).Get(rawURL)
	if errors.Is(err, resty.ErrResponseBodyTooLarge) {
		return Response{}, fmt.Errorf("%s: %w", rawURL, ErrTooLarge)
	}
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", rawURL, err)
	}
	return Response{Body: resp.Body(), ContentType: resp.Header().Get("Content-Type")}, nil
}

// Status is the HTTP status of an unsuccessful response Get returned, or 0
// when err is not one.
func Status(err error) int {
	if status := new(httpclient.ResponseError); errors.As(err, &status) {
		return status.StatusCode
	}
	return 0
}
