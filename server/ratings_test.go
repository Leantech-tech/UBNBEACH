package main

import (
	"math"
	"testing"
)

func TestCombineRatings(t *testing.T) {
	media, total := combineRatings(4, 1, 4.5, 2)
	if total != 3 || math.Abs(media-4.3333333333) > 1e-6 {
		t.Fatalf("média combinada inesperada: %v, %d", media, total)
	}
	media, total = combineRatings(4.8, 45, 0, 0)
	if total != 45 || media != 4.8 {
		t.Fatalf("sem Google deveria manter a nota original: %v, %d", media, total)
	}
	media, total = combineRatings(0, 0, 4.8, 45)
	if total != 45 || media != 4.8 {
		t.Fatalf("só Google deveria usar a nota do Google: %v, %d", media, total)
	}
	media, total = combineRatings(0, 0, 0, 0)
	if total != 0 || media != 0 {
		t.Fatalf("sem avaliações deveria zerar: %v, %d", media, total)
	}
}
