package idgen

import (
	"fmt"

	"github.com/sony/sonyflake"
)

const base62Chars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
const base = 62

// IDGenerator generates unique IDs using Sonyflake and encodes them to Base62.
type IDGenerator struct {
	sf *sonyflake.Sonyflake
}

// NewIDGenerator creates a new ID generator instance.
func NewIDGenerator(machineID uint16) *IDGenerator {
	sf := sonyflake.NewSonyflake(sonyflake.Settings{
		MachineID: func() (uint16, error) {
			return machineID, nil
		},
	})

	if sf == nil {
		panic("sonyflake: start time is too far in the past or machine ID is invalid")
	}

	return &IDGenerator{sf: sf}
}

// Generate generates a unique ID and its Base62-encoded short code.
// Sonyflake.NextID() is already goroutine-safe.
func (g *IDGenerator) Generate() (uint64, string, error) {
	id, err := g.sf.NextID()
	if err != nil {
		return 0, "", fmt.Errorf("failed to generate sonyflake id: %w", err)
	}

	return id, EncodeBase62(id), nil
}

// EncodeBase62 converts a uint64 to a Base62 string.
func EncodeBase62(num uint64) string {
	if num == 0 {
		return string(base62Chars[0])
	}

	var result []byte
	for num > 0 {
		remainder := num % base
		result = append(result, base62Chars[remainder])
		num = num / base
	}

	// Reverse the string since we built it backwards
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}

	return string(result)
}

// DecodeBase62 converts a Base62 string back to uint64.
func DecodeBase62(s string) (uint64, error) {
	var result uint64
	for _, c := range s {
		var value uint64
		switch {
		case c >= '0' && c <= '9':
			value = uint64(c - '0')
		case c >= 'a' && c <= 'z':
			value = uint64(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			value = uint64(c-'A') + 36
		default:
			return 0, fmt.Errorf("invalid character in base62 string: %c", c)
		}
		result = result*base + value
	}
	return result, nil
}
