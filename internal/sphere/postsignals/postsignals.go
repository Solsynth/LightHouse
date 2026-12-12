// Package postsignals holds the scoring rules shared by the timeline and the
// featured-post selector. Both surfaces read the same Decisions API scores, but
// featured selection rewards quality more strongly because it is a curated
// surface rather than an open feed.
package postsignals

const (
	// Feed penalties. They are deliberately bounded so a low score reduces
	// distribution without hiding a post.
	SpamWeight      = 4.0
	ToxicityWeight  = 3.0
	ClickbaitWeight = 1.5
	QualityWeight   = 1.5
	PenaltyCap      = 6.0

	// Featured selection starts from the engagement score and adjusts it.
	// Quality adds up to ten points; clear spam, toxicity, or clickbait is
	// pushed out even when it attracted attention.
	FeaturedQualityBonus     = 10.0
	FeaturedSpamPenalty      = 20.0
	FeaturedToxicityPenalty  = 25.0
	FeaturedClickbaitPenalty = 8.0

	FeaturedSpamCeiling      = 0.8
	FeaturedToxicityCeiling  = 0.8
	FeaturedClickbaitCeiling = 0.9
)

// Penalty is the derank amount for an open feed.
func Penalty(spam, toxicity, clickbait, quality float64) float64 {
	penalty := spam*SpamWeight +
		toxicity*ToxicityWeight +
		clickbait*ClickbaitWeight +
		(1-quality)*QualityWeight
	if penalty < 0 {
		return 0
	}
	if penalty > PenaltyCap {
		return PenaltyCap
	}
	return penalty
}

// FeaturedEligible rejects posts that are too clearly spammy, toxic, or
// clickbait-driven for a curated surface. Missing signals are handled by the
// caller, which treats a post without a row as neutral.
func FeaturedEligible(spam, toxicity, clickbait float64) bool {
	return spam < FeaturedSpamCeiling &&
		toxicity < FeaturedToxicityCeiling &&
		clickbait < FeaturedClickbaitCeiling
}

// FeaturedScore adjusts an engagement score. quality is 0..1.
func FeaturedScore(engagement, spam, toxicity, clickbait, quality float64) float64 {
	return engagement +
		quality*FeaturedQualityBonus -
		spam*FeaturedSpamPenalty -
		toxicity*FeaturedToxicityPenalty -
		clickbait*FeaturedClickbaitPenalty
}
