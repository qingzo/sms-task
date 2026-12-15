package service

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"qr-task2/internal/model"
)

// Characters excluding 0/O/1/I for readability
const codeChars = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func GenerateCardCode() string {
	parts := make([]string, 3)
	for i := range parts {
		seg := make([]byte, 4)
		for j := range seg {
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeChars))))
			seg[j] = codeChars[n.Int64()]
		}
		parts[i] = string(seg)
	}
	return strings.Join(parts, "-")
}

func BuildCards(count, credits int, expiresDays int, batchNo, remark string) []model.Card {
	cards := make([]model.Card, count)
	var expiresAt *time.Time
	if expiresDays > 0 {
		t := time.Now().AddDate(0, 0, expiresDays)
		expiresAt = &t
	}
	for i := range cards {
		cards[i] = model.Card{
			Code:      GenerateCardCode(),
			Total:     credits,
			Status:    "active",
			ExpiresAt: expiresAt,
			BatchNo:   batchNo,
			Remark:    remark,
		}
	}
	return cards
}

func GenerateTaskNo() string {
	now := time.Now()
	n, _ := rand.Int(rand.Reader, big.NewInt(9999))
	return fmt.Sprintf("T%s%04d", now.Format("0102150405"), n.Int64())
}

// GeneratePairCode returns the 4-digit code a phone shows while waiting for approval.
func GeneratePairCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	return fmt.Sprintf("%04d", 1000+n.Int64())
}

func jsonRaw(v map[string]any) *json.RawMessage {
	if len(v) == 0 {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	r := json.RawMessage(b)
	return &r
}
