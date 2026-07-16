package usecase

import (
	"context"
	"sync"
	"testing"
	"time"

	cacheMocks "github.com/LoopLip/highload-url-shortener/internal/repository/cache/mock"
	repoMocks "github.com/LoopLip/highload-url-shortener/internal/repository/mock"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/pkg/idgen"
	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestLinkUseCase_Get_CacheHit(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := repoMocks.NewMockLinkRepository(ctrl)
	mockCache := cacheMocks.NewMockLinkCache(ctrl)
	gen := idgen.NewIDGenerator(1)

	uc := NewLinkUseCase(mockRepo, nil, mockCache, gen, nil)

	mockCache.EXPECT().GetURL(gomock.Any(), "abc").Return("http://example.com", nil)
	mockCache.EXPECT().IncrementStats(gomock.Any(), "abc", "127.0.0.1").Return(nil).AnyTimes()
	mockRepo.EXPECT().GetByShortCode(gomock.Any(), gomock.Any()).Times(0)

	url, err := uc.Get(context.Background(), "abc", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, "http://example.com", url)

	time.Sleep(50 * time.Millisecond) // Allow async tasks to finish.
}

func TestLinkUseCase_Get_CacheMiss_DBHit(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := repoMocks.NewMockLinkRepository(ctrl)
	mockCache := cacheMocks.NewMockLinkCache(ctrl)
	gen := idgen.NewIDGenerator(1)

	uc := NewLinkUseCase(mockRepo, nil, mockCache, gen, nil)

	mockCache.EXPECT().GetURL(gomock.Any(), "abc").Return("", cache.ErrLinkNotInCache)
	mockRepo.EXPECT().GetByShortCode(gomock.Any(), "abc").Return(&domain.Link{ShortCode: "abc", OriginalURL: "http://db.com"}, nil)
	mockCache.EXPECT().SetURL(gomock.Any(), "abc", "http://db.com").Return(nil).AnyTimes()
	mockCache.EXPECT().IncrementStats(gomock.Any(), "abc", "127.0.0.1").Return(nil).AnyTimes()

	url, err := uc.Get(context.Background(), "abc", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, "http://db.com", url)

	time.Sleep(50 * time.Millisecond)
}

func TestLinkUseCase_Get_CacheMiss_DBNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := repoMocks.NewMockLinkRepository(ctrl)
	mockCache := cacheMocks.NewMockLinkCache(ctrl)
	gen := idgen.NewIDGenerator(1)

	uc := NewLinkUseCase(mockRepo, nil, mockCache, gen, nil)

	mockCache.EXPECT().GetURL(gomock.Any(), "abc").Return("", cache.ErrLinkNotInCache)
	mockRepo.EXPECT().GetByShortCode(gomock.Any(), "abc").Return(nil, repository.ErrLinkNotFound)
	mockCache.EXPECT().IncrementStats(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)

	_, err := uc.Get(context.Background(), "abc", "127.0.0.1")
	assert.ErrorIs(t, err, repository.ErrLinkNotFound)
}

func TestLinkUseCase_Get_SingleflightProtection(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockRepo := repoMocks.NewMockLinkRepository(ctrl)
	mockCache := cacheMocks.NewMockLinkCache(ctrl)
	gen := idgen.NewIDGenerator(1)

	uc := NewLinkUseCase(mockRepo, nil, mockCache, gen, nil)

	mockCache.EXPECT().GetURL(gomock.Any(), "abc").Return("", cache.ErrLinkNotInCache).AnyTimes()
	mockCache.EXPECT().SetURL(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	mockCache.EXPECT().IncrementStats(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

	// Expect exactly 1 DB call (singleflight deduplication).
	mockRepo.EXPECT().GetByShortCode(gomock.Any(), "abc").DoAndReturn(func(ctx context.Context, code string) (*domain.Link, error) {
		time.Sleep(10 * time.Millisecond)
		return &domain.Link{ShortCode: "abc", OriginalURL: "http://example.com"}, nil
	}).Times(1)

	var wg sync.WaitGroup
	workers := 100

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			url, err := uc.Get(context.Background(), "abc", "127.0.0.1")
			require.NoError(t, err)
			assert.Equal(t, "http://example.com", url)
		}()
	}

	wg.Wait()
	time.Sleep(100 * time.Millisecond) // Allow async tasks to finish.
}
