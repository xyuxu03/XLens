package api

import (
	"github.com/gin-gonic/gin"
)

// SecurityHeaders sets baseline security response headers for the API and the
// embedded console (audit P2-1). CSP allows inline styles (Naive UI injects
// runtime style attributes) and data:/blob: images (iconify/avatars), while
// locking scripts and frames down to same-origin.
func SecurityHeaders() gin.HandlerFunc {
	const csp = "default-src 'self'; img-src 'self' data: blob:; " +
		"style-src 'self' 'unsafe-inline'; script-src 'self'; " +
		"font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
		"base-uri 'self'; frame-ancestors 'none'"
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", csp)
		c.Next()
	}
}
