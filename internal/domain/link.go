package domain

import "time"

type Link struct {
	ID          uint64
	ShortCode   string
	OriginalURL string
	CreatedAt   time.Time
}

type Stats struct {
	ShortCode    string
	TotalClicks  uint64
	UniqueClicks uint64
	LastUpdated  time.Time
}
