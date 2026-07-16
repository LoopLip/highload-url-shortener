package http

import (
	"net/http"
	"net/http/pprof"

	"github.com/gin-gonic/gin"
)

func NewRouter(h *Handler) (*gin.Engine, *IPRateLimiter) {
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()

	r.Use(RequestIDMiddleware())
	r.Use(LoggerMiddleware())
	r.Use(gin.Recovery())

	// Inicialization Rate Limiter
	rateLimiter := NewIPRateLimiter(1000, 2000)

	// Group for pprof
	pprofGroup := r.Group("/debug/pprof")
	{
		pprofGroup.GET("/", gin.WrapF(pprof.Index))
		pprofGroup.GET("/cmdline", gin.WrapF(pprof.Cmdline))
		pprofGroup.GET("/profile", gin.WrapF(pprof.Profile))
		pprofGroup.GET("/symbol", gin.WrapF(pprof.Symbol))
		pprofGroup.GET("/trace", gin.WrapF(pprof.Trace))
		pprofGroup.GET("/:name", gin.WrapH(pprof.Handler(":name")))
	}

	// Healthcheck
	r.GET("/health", func(c *gin.Context) { c.String(200, "OK") })

	r.GET("/favicon.ico", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	// Group API v1
	api := r.Group("/api/v1")
	{
		api.POST("/links", RateLimitMiddleware(rateLimiter), h.Create)
		api.GET("/links/:short_code/stats", h.GetStats)
	}

	r.GET("/:short_code", RateLimitMiddleware(rateLimiter), h.Redirect)

	return r, rateLimiter
}
