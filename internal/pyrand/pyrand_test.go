package pyrand

import (
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestTheDrawsArePythons(t *testing.T) {
	type stream struct {
		Number   *int64           `json:"number"`
		Text     *string          `json:"text"`
		N        int              `json:"n"`
		Few      int              `json:"few"`
		Random   reference.Floats `json:"random"`
		Choices  []int            `json:"choices"`
		Sample   []int            `json:"sample"`
		Choice   []int            `json:"choice"`
		Shuffled []int            `json:"shuffled"`
		Uniform  reference.Float  `json:"uniform"`
		Bits     string           `json:"bits"`
		Many     reference.Float  `json:"many"`
	}
	upTo := func(n int) []int {
		numbers := make([]int, n)
		for i := range numbers {
			numbers[i] = i
		}
		return numbers
	}
	reference.Each(t, "draws", func(c stream) error {
		var r *Random
		var seed string
		if c.Text != nil {
			r, seed = NewString(*c.Text), strconv.Quote(*c.Text)
		} else {
			r, seed = New(*c.Number), strconv.FormatInt(*c.Number, 10)
		}
		for _, want := range c.Random {
			if got := r.Float64(); !want.Is(got) {
				return reference.Different("random() after seed "+seed, got, want)
			}
		}
		numbers := upTo(c.N)
		if got := Choices(r, numbers, c.Few); !slices.Equal(got, c.Choices) {
			return reference.Different("choices() after seed "+seed, got, c.Choices)
		}
		if got := Sample(r, numbers, min(c.Few, c.N)); !slices.Equal(got, c.Sample) {
			return reference.Different("sample() after seed "+seed, got, c.Sample)
		}
		for _, want := range c.Choice {
			if got := Choice(r, numbers); got != want {
				return reference.Different("choice() after seed "+seed, got, want)
			}
		}
		shuffled := upTo(c.Few)
		if Shuffle(r, shuffled); !slices.Equal(shuffled, c.Shuffled) {
			return reference.Different("shuffle() after seed "+seed, shuffled, c.Shuffled)
		}
		if got := r.Uniform(-0.25, 0.75); !c.Uniform.Is(got) {
			return reference.Different("uniform() after seed "+seed, got, c.Uniform)
		}
		if got := strconv.FormatUint(r.Bits(47), 10); got != c.Bits {
			return reference.Different("getrandbits(47) after seed "+seed, got, c.Bits)
		}
		var last float64
		for range 700 {
			last = r.Float64()
		}
		if !c.Many.Is(last) {
			return reference.Different("the 700th random() after seed "+seed, last, c.Many)
		}
		return nil
	})
}

func TestThereMustBeEnoughToDrawFrom(t *testing.T) {
	for name, draw := range map[string]func(){
		"choice among nothing":       func() { Choice(New(1), []int{}) },
		"sample of more than exists": func() { Sample(New(1), []int{1, 2}, 3) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("it did not refuse")
				}
			}()
			draw()
		})
	}
}
