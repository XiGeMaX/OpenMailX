package windowconfig

import "testing"

func TestFitToWorkAreaKeepsPreferredSizeWhenItFits(t *testing.T) {
	got := fitToWorkArea(preferred(), 1920, 1040, 96)
	if got != preferred() {
		t.Fatalf("fitToWorkArea() = %+v, want %+v", got, preferred())
	}
}

func TestFitToWorkAreaAccountsForWindowsDPIScaling(t *testing.T) {
	tests := []struct {
		name       string
		workWidth  int
		workHeight int
		dpi        uint
		want       Config
	}{
		{
			name:       "125 percent on a 1920 by 1080 display",
			workWidth:  1920,
			workHeight: 1040,
			dpi:        120,
			want: Config{
				Width:     1440,
				Height:    768,
				MinWidth:  960,
				MinHeight: 620,
			},
		},
		{
			name:       "150 percent on a 1920 by 1080 display",
			workWidth:  1920,
			workHeight: 1040,
			dpi:        144,
			want: Config{
				Width:     1216,
				Height:    629,
				MinWidth:  960,
				MinHeight: 620,
			},
		},
		{
			name:       "200 percent on a 1920 by 1080 display",
			workWidth:  1920,
			workHeight: 1040,
			dpi:        192,
			want: Config{
				Width:     896,
				Height:    456,
				MinWidth:  896,
				MinHeight: 456,
			},
		},
		{
			name:       "150 percent on a 4K display",
			workWidth:  3840,
			workHeight: 2080,
			dpi:        144,
			want:       preferred(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := fitToWorkArea(preferred(), test.workWidth, test.workHeight, test.dpi)
			if got != test.want {
				t.Fatalf("fitToWorkArea() = %+v, want %+v", got, test.want)
			}
			if got.Width <= 0 || got.MinWidth > got.Width {
				t.Fatalf("invalid width bounds: %+v", got)
			}
			if got.MinHeight > got.Height {
				t.Fatalf("invalid height bounds: %+v", got)
			}
		})
	}
}

func TestFitToWorkAreaReducesMinimumSizeForSmallWorkAreas(t *testing.T) {
	got := fitToWorkArea(preferred(), 640, 480, 0)
	want := Config{
		Width:     576,
		Height:    416,
		MinWidth:  576,
		MinHeight: 416,
	}
	if got != want {
		t.Fatalf("fitToWorkArea() = %+v, want %+v", got, want)
	}
}

func TestFitToWorkAreaPreservesPreferredSizeWithoutWorkAreaData(t *testing.T) {
	got := fitToWorkArea(preferred(), 0, 0, 144)
	if got != preferred() {
		t.Fatalf("fitToWorkArea() = %+v, want %+v", got, preferred())
	}
}
