package datasync

import (
	"compress/gzip"
	"strings"

	"github.com/gin-gonic/gin"
)

type gzipWriter struct {
	gin.ResponseWriter
	gz *gzip.Writer
}

func (w *gzipWriter) Write(b []byte) (int, error) {
	w.Header().Del("Content-Length")
	return w.gz.Write(b)
}

func (w *gzipWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

// compress উত্তর gzip করে — বহু বছরের লেনদেনও যেন ৪.৫ MB সীমার অনেক নিচে থাকে।
func compress(c *gin.Context) {
	if !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
		c.Next()
		return
	}
	c.Header("Content-Encoding", "gzip")
	c.Header("Vary", "Accept-Encoding")
	gz := gzip.NewWriter(c.Writer)
	c.Writer = &gzipWriter{c.Writer, gz}
	defer gz.Close()
	c.Next()
}
