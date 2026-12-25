package cache

import (
	"errors"
	"testing"
)

func TestValue(t *testing.T) {
	var c Value[int]
	loads := 0
	get := func(fail bool) (int, error) {
		return c.Get(func() (int, error) {
			loads++
			if fail {
				return 0, errors.New("down")
			}
			return loads, nil
		})
	}
	if _, err := get(true); err == nil {
		t.Fatal("load error must be returned")
	}
	if v, err := get(false); v != 2 || err != nil {
		t.Fatalf("a failed load must not be cached: %d %v", v, err)
	}
	if v, _ := get(false); v != 2 {
		t.Fatalf("second read must be cached, got %d", v)
	}
	c.Invalidate()
	if v, _ := get(false); v != 3 {
		t.Fatalf("read after Invalidate must reload, got %d", v)
	}
}
