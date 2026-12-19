package repository

import "testing"

func TestStatusPeneranganDariLevelAI(t *testing.T) {
	cases := []struct {
		level int16
		want  string
	}{
		{1, StatusTerang},
		{2, StatusRedup},
		{3, StatusGelap},
	}
	for _, tc := range cases {
		got, err := StatusPeneranganDariLevelAI(tc.level)
		if err != nil {
			t.Fatalf("level %d: %v", tc.level, err)
		}
		if got != tc.want {
			t.Errorf("level %d: dapat %q, ingin %q", tc.level, got, tc.want)
		}
	}
	if _, err := StatusPeneranganDariLevelAI(0); err == nil {
		t.Error("level 0 seharusnya menghasilkan error")
	}
}

func TestStatusPeneranganDariKondisiPerbaikan(t *testing.T) {
	cases := []struct {
		kondisi string
		want    string
		ok      bool
	}{
		{"baik", StatusTerang, true},
		{"redup", StatusRedup, true},
		{"gelap", StatusGelap, true},
		{"belum_diketahui", "", false},
		{"lainnya", "", false},
	}
	for _, tc := range cases {
		got, ok := StatusPeneranganDariKondisiPerbaikan(tc.kondisi)
		if ok != tc.ok || got != tc.want {
			t.Errorf("kondisi %q: dapat (%q, %v), ingin (%q, %v)",
				tc.kondisi, got, ok, tc.want, tc.ok)
		}
	}
}
