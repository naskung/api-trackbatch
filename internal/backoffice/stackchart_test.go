package backoffice

import (
	"slices"
	"testing"
)

func TestStackMarksFillTheColumnWithGapsAndRoundOnlyTheTop(t *testing.T) {
	parts := []stackInput{{slot: "s1"}, {slot: "s2"}, {slot: "rest"}}
	cases := []struct {
		name   string
		values []int64
		want   []stackMark
	}{
		{"nothing", []int64{0, 0, 0}, nil},
		{"one group", []int64{0, 50, 0}, []stackMark{{"s2", 96, 8, 4}, {"s2", 100, 76, 0}}},
		{"three groups", []int64{50, 25, 25}, []stackMark{{"s1", 96, 80, 0}, {"s2", 56, 38, 0}, {"rest", 16, 8, 4}, {"rest", 20, 34, 0}}},
		{"small groups stay visible", []int64{98, 1, 1}, []stackMark{{"s1", 20, 156, 0}, {"s2", 16, 2, 0}, {"rest", 12, 2, 0}}},
	}
	for _, tc := range cases {
		if got := stackMarks(parts, tc.values, 100, 4); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
