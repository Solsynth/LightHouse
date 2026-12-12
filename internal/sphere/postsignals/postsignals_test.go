package postsignals

import (
	"math"
	"testing"
)

func TestPenalty(t *testing.T) {
	if got := Penalty(0, 0, 0, 1); got != 0 {
		t.Fatalf("clean post penalty = %v, want 0", got)
	}
	if got := Penalty(1, 0, 0, 1); math.Abs(got-SpamWeight) > 1e-9 {
		t.Fatalf("spam penalty = %v, want %v", got, SpamWeight)
	}
	if got := Penalty(0, 0, 0, 0); math.Abs(got-QualityWeight) > 1e-9 {
		t.Fatalf("low-quality penalty = %v, want %v", got, QualityWeight)
	}
	if got := Penalty(1, 1, 1, 0); got != PenaltyCap {
		t.Fatalf("combined penalty = %v, want the cap %v", got, PenaltyCap)
	}
}

func TestFeaturedEligible(t *testing.T) {
	cases := []struct {
		name                      string
		spam, toxicity, clickbait float64
		want                      bool
	}{
		{"clean", 0, 0, 0, true},
		{"spam", FeaturedSpamCeiling, 0, 0, false},
		{"toxicity", 0, FeaturedToxicityCeiling, 0, false},
		{"clickbait", 0, 0, FeaturedClickbaitCeiling, false},
		{"borderline clean", 0.1, 0.1, 0.1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FeaturedEligible(tc.spam, tc.toxicity, tc.clickbait); got != tc.want {
				t.Fatalf("FeaturedEligible(%v,%v,%v) = %v, want %v", tc.spam, tc.toxicity, tc.clickbait, got, tc.want)
			}
		})
	}
}

func TestFeaturedScoreRewardsQualityAndPenalizesRisk(t *testing.T) {
	base := FeaturedScore(20, 0, 0, 0, 0.5)
	high := FeaturedScore(20, 0, 0, 0, 0.9)
	low := FeaturedScore(20, 0, 0, 0, 0.1)
	if !(high > base && base > low) {
		t.Fatalf("quality order = high %v base %v low %v", high, base, low)
	}

	spam := FeaturedScore(20, 0.6, 0, 0, 0.5)
	toxic := FeaturedScore(20, 0, 0.6, 0, 0.5)
	clickbait := FeaturedScore(20, 0, 0, 0.6, 0.5)
	if !(base > spam && base > toxic && base > clickbait) {
		t.Fatalf("risk scores did not lower the result: base %v spam %v toxic %v clickbait %v", base, spam, toxic, clickbait)
	}
}
