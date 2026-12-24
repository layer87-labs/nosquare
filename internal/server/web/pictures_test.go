package web

import (
	"strconv"
	"testing"
)

func TestPicturesForgetTheOldest(t *testing.T) {
	p := &pictures{}
	quarter := make([]byte, maxPictures/4)
	for i := range 4 {
		p.put(strconv.Itoa(i), quarter)
	}
	p.put("3", quarter) // again
	if p.get("0") == nil {
		t.Fatal("four quarters do not fit")
	}
	p.put("4", quarter)
	if p.get("0") == nil || p.get("1") != nil || p.get("4") == nil || p.size != maxPictures {
		t.Errorf("the one looked at longest ago has to go: %d bytes", p.size)
	}
}
