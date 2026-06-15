package controller

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
)

const bufferedWriterNoWritten = -1

type bufferedResponseWriter struct {
	original gin.ResponseWriter
	header   http.Header
	body     bytes.Buffer
	status   int
	size     int
}

var _ gin.ResponseWriter = (*bufferedResponseWriter)(nil)

func newBufferedResponseWriter(original gin.ResponseWriter) *bufferedResponseWriter {
	header := make(http.Header, len(original.Header()))
	for key, values := range original.Header() {
		header[key] = append([]string(nil), values...)
	}

	return &bufferedResponseWriter{
		original: original,
		header:   header,
		status:   http.StatusOK,
		size:     bufferedWriterNoWritten,
	}
}

func (w *bufferedResponseWriter) Header() http.Header {
	return w.header
}

func (w *bufferedResponseWriter) WriteHeader(code int) {
	if code <= 0 || w.Written() {
		return
	}
	w.status = code
}

func (w *bufferedResponseWriter) WriteHeaderNow() {
	if !w.Written() {
		w.size = 0
	}
}

func (w *bufferedResponseWriter) Write(data []byte) (int, error) {
	w.WriteHeaderNow()
	n, err := w.body.Write(data)
	w.size += n
	return n, err
}

func (w *bufferedResponseWriter) WriteString(s string) (int, error) {
	w.WriteHeaderNow()
	n, err := io.WriteString(&w.body, s)
	w.size += n
	return n, err
}

func (w *bufferedResponseWriter) Written() bool {
	return w.size != bufferedWriterNoWritten
}

func (w *bufferedResponseWriter) Status() int {
	return w.status
}

func (w *bufferedResponseWriter) Size() int {
	return w.size
}

func (w *bufferedResponseWriter) BodyBytes() []byte {
	if w == nil {
		return nil
	}
	return w.body.Bytes()
}

func (w *bufferedResponseWriter) Flush() {
	w.WriteHeaderNow()
}

func (w *bufferedResponseWriter) FlushTo(target gin.ResponseWriter) error {
	for key := range target.Header() {
		target.Header().Del(key)
	}
	for key, values := range w.header {
		for _, value := range values {
			target.Header().Add(key, value)
		}
	}

	if !w.Written() {
		return nil
	}

	target.WriteHeader(w.status)
	if w.body.Len() == 0 {
		target.WriteHeaderNow()
		return nil
	}
	_, err := target.Write(w.body.Bytes())
	return err
}

func (w *bufferedResponseWriter) Unwrap() http.ResponseWriter {
	return w.original
}

func (w *bufferedResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.original.Hijack()
}

func (w *bufferedResponseWriter) CloseNotify() <-chan bool {
	return w.original.CloseNotify()
}

func (w *bufferedResponseWriter) Pusher() http.Pusher {
	return w.original.Pusher()
}
