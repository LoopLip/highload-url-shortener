package idgen

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeBase62(t *testing.T) {
	tests := []struct {
		name     string
		input    uint64
		expected string
	}{
		{"Zero", 0, "0"},
		{"One digit", 1, "1"},
		{"Last one digit", 61, "Z"},
		{"First two digits", 62, "10"},
		{"Large number", 123456789, "8m0Kx"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := EncodeBase62(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestDecodeBase62(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected uint64
		wantErr  bool
	}{
		{"Zero", "0", 0, false},
		{"One digit", "1", 1, false},
		{"Large number", "8m0Kx", 123456789, false},
		{"Invalid char", "8m0k!", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := DecodeBase62(tt.input)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.expected, result)
			}
		})
	}
}

func TestEncodeDecodeBase62_RoundTrip(t *testing.T) {
	// Проверяем, что Encode -> Decode дает исходное число
	numbers := []uint64{0, 1, 61, 62, 9999999, 9223372036854775807}
	for _, num := range numbers {
		encoded := EncodeBase62(num)
		decoded, err := DecodeBase62(encoded)
		require.NoError(t, err)
		assert.Equal(t, num, decoded, "round trip failed for number %d, encoded as %s", num, encoded)
	}
}

func TestIDGenerator_Generate_Uniqueness(t *testing.T) {
	gen := NewIDGenerator(1)

	ids := make(map[string]struct{})
	var mu sync.Mutex

	var wg sync.WaitGroup
	workers := 100
	countPerWorker := 100

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < countPerWorker; j++ {
				_, id, err := gen.Generate()
				require.NoError(t, err)

				mu.Lock()
				_, exists := ids[id]
				mu.Unlock()

				assert.False(t, exists, "generated duplicate ID: %s", id)

				mu.Lock()
				ids[id] = struct{}{}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	// Проверяем, что сгенерировалось ровно 10000 уникальных ID
	assert.Len(t, ids, workers*countPerWorker)
}

func BenchmarkEncodeBase62(b *testing.B) {
	for i := 0; i < b.N; i++ {
		EncodeBase62(uint64(i))
	}
}

func BenchmarkIDGenerator_Generate(b *testing.B) {
	gen := NewIDGenerator(1)
	b.ReportAllocs()

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, _, _ = gen.Generate()
	}
}
