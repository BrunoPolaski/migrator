package migrator

import (
	"slices"
	"testing"
)

func TestAppliedDownFiles(t *testing.T) {
	files := []string{"1_a_down.sql", "2_b_down.sql", "3_c_down.sql"}
	cases := []struct {
		name    string
		applied []string
		limit   int
		want    []string
	}{
		{"one of three", []string{"1_a_up.sql", "2_b_up.sql", "3_c_up.sql"}, 1, []string{"3_c_down.sql"}},
		{"two of three", []string{"1_a_up.sql", "2_b_up.sql", "3_c_up.sql"}, 2, []string{"2_b_down.sql", "3_c_down.sql"}},
		{"more than exist", []string{"1_a_up.sql", "2_b_up.sql"}, 5, []string{"1_a_down.sql", "2_b_down.sql"}},
		{"pending ignored", []string{"1_a_up.sql", "2_b_up.sql"}, 1, []string{"2_b_down.sql"}},
		{"no limit", []string{"1_a_up.sql", "2_b_up.sql"}, 0, []string{"1_a_down.sql", "2_b_down.sql"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := appliedDownFiles(files, c.applied, c.limit); !slices.Equal(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}
