package timeline

import (
	"math"
	"testing"

	"src.solsynth.dev/sosys/lighthouse/internal/sphere/model"
	"src.solsynth.dev/sosys/lighthouse/internal/sphere/postsignals"
)

func rankedPost(id, publisher string, categories []string, rank float64) rankedCandidate {
	post := model.Post{ID: id, PublisherID: publisher}
	for _, category := range categories {
		post.Categories = append(post.Categories, model.PostCategory{ID: category})
	}
	return rankedCandidate{post: post, rank: rank}
}

func selectedIDs(posts []model.Post) []string {
	out := make([]string, 0, len(posts))
	for i := range posts {
		out = append(out, posts[i].ID)
	}
	return out
}

// A second post from the same publisher is pushed behind a slightly weaker post
// from another publisher. The old loop recorded this penalty but kept the
// original order, so the penalty never changed what a reader saw.
func TestSelectRankedPostsAppliesPublisherPenalty(t *testing.T) {
	visible := []rankedCandidate{
		rankedPost("a1", "a", nil, 10),
		rankedPost("a2", "a", nil, 9.8),
		rankedPost("b1", "b", nil, 9.0),
	}
	got := selectedIDs(selectRankedPosts(visible, 2))
	if len(got) != 2 || got[0] != "a1" || got[1] != "b1" {
		t.Fatalf("selected %v, want [a1 b1]", got)
	}
}

// Categories from automatic or human labels both spread the feed: a second post
// in an already seen category gives way to another topic.
func TestSelectRankedPostsAppliesCategoryPenalty(t *testing.T) {
	visible := []rankedCandidate{
		rankedPost("a1", "a", []string{"tech"}, 10),
		rankedPost("b1", "b", []string{"tech"}, 9.2),
		rankedPost("c1", "c", []string{"music"}, 9.1),
	}
	got := selectedIDs(selectRankedPosts(visible, 2))
	if len(got) != 2 || got[0] != "a1" || got[1] != "c1" {
		t.Fatalf("selected %v, want [a1 c1]", got)
	}
}

func TestSelectRankedPostsRecordsAdjustedDebugRank(t *testing.T) {
	visible := []rankedCandidate{
		rankedPost("a1", "a", nil, 10),
		rankedPost("a2", "a", nil, 9.8),
	}
	posts := selectRankedPosts(visible, 2)
	if len(posts) != 2 {
		t.Fatalf("selected %d posts, want 2", len(posts))
	}
	if posts[0].DebugRank != 10 {
		t.Errorf("first debug rank = %v, want 10", posts[0].DebugRank)
	}
	want := 9.8 - publisherRepeatPenalty
	if math.Abs(posts[1].DebugRank-want) > 1e-9 {
		t.Errorf("second debug rank = %v, want %v", posts[1].DebugRank, want)
	}
}

func TestSelectRankedPostsHonoursTakeAndEmptyInput(t *testing.T) {
	if got := selectRankedPosts(nil, 5); len(got) != 0 {
		t.Fatalf("empty input selected %v", selectedIDs(got))
	}
	visible := []rankedCandidate{
		rankedPost("a", "a", nil, 1),
		rankedPost("b", "b", nil, 2),
	}
	if got := selectedIDs(selectRankedPosts(visible, 10)); len(got) != 2 {
		t.Fatalf("selected %v, want both posts", got)
	}
	if got := selectRankedPosts(visible, 1); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("take=1 selected %v, want [b]", selectedIDs(got))
	}
}

func TestSignalPenaltyBuriesSpamAndLowQuality(t *testing.T) {
	if got := postsignals.Penalty(0, 0, 0, 1); got != 0 {
		t.Fatalf("clean post penalty = %v, want 0", got)
	}
	if got := postsignals.Penalty(1, 0, 0, 1); math.Abs(got-postsignals.SpamWeight) > 1e-9 {
		t.Fatalf("spam penalty = %v, want %v", got, postsignals.SpamWeight)
	}
	if got := postsignals.Penalty(0, 0, 0, 0); math.Abs(got-postsignals.QualityWeight) > 1e-9 {
		t.Fatalf("low-quality penalty = %v, want %v", got, postsignals.QualityWeight)
	}
	if got := postsignals.Penalty(1, 1, 1, 0); got != postsignals.PenaltyCap {
		t.Fatalf("combined penalty = %v, want the cap %v", got, postsignals.PenaltyCap)
	}
}
