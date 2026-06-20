package http

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/LoopLip/highload-url-shortener/internal/usecase"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	uc *usecase.LinkUseCase
}

func NewHandler(uc *usecase.LinkUseCase) *Handler {
	return &Handler{uc: uc}
}

type createLinkRequest struct {
	OriginalURL string `json:"original_url" binding:"required,url"`
}

type createLinkResponse struct {
	ShortCode string `json:"short_code"`
	ShortURL  string `json:"short_url"`
}

// Create handles POST /api/v1/links
func (h *Handler) Create(c *gin.Context) {
	var req createLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body or url format"})
		return
	}

	idempotencyKey := c.GetHeader("Idempotency-Key")
	if idempotencyKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Idempotency-Key header is required"})
		return
	}

	link, err := h.uc.Create(c.Request.Context(), req.OriginalURL)
	if err != nil {
		slog.Error("failed to create link", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	shortURL := scheme + "://" + c.Request.Host + "/" + link.ShortCode

	response := createLinkResponse{
		ShortCode: link.ShortCode,
		ShortURL:  shortURL,
	}
	c.JSON(http.StatusCreated, response)
}

// Redirect handles GET /:short_code
func (h *Handler) Redirect(c *gin.Context) {
	shortCode := c.Param("short_code")

	originalURL, err := h.uc.Get(c.Request.Context(), shortCode, c.ClientIP())
	if err != nil {
		if errors.Is(err, repository.ErrLinkNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "link not found"})
			return
		}
		slog.Error("failed to get link", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	c.Redirect(http.StatusFound, originalURL)
}

// GetStats handles GET /api/v1/links/:short_code/stats
func (h *Handler) GetStats(c *gin.Context) {
	shortCode := c.Param("short_code")

	stats, err := h.uc.GetStats(c.Request.Context(), shortCode)
	if err != nil {
		if errors.Is(err, repository.ErrLinkNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "link not found"})
			return
		}
		slog.Error("failed to get stats", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	c.JSON(http.StatusOK, stats)
}
