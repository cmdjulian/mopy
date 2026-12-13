package utils

import (
	"reflect"
	"sort"
	"testing"
)

func TestRemoveDuplicate(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "nil slice",
			in:   nil,
			want: nil,
		},
		{
			name: "empty slice",
			in:   []string{},
			want: nil,
		},
		{
			name: "no duplicates",
			in:   []string{"a", "b", "c"},
			want: []string{"a", "b", "c"},
		},
		{
			name: "with duplicates",
			in:   []string{"a", "b", "a", "c", "b", "d"},
			want: []string{"a", "b", "c", "d"},
		},
		{
			name: "all identical",
			in:   []string{"x", "x", "x"},
			want: []string{"x"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RemoveDuplicate(tt.in)
			if tt.want == nil {
				if len(got) != 0 {
					t.Fatalf("RemoveDuplicate(%v) = %v, want empty/nil", tt.in, got)
				}
				return
			}
			gotSorted := append([]string(nil), got...)
			wantSorted := append([]string(nil), tt.want...)
			sort.Strings(gotSorted)
			sort.Strings(wantSorted)
			if !reflect.DeepEqual(gotSorted, wantSorted) {
				t.Errorf("RemoveDuplicate(%v) = %v, want %v (unordered)", tt.in, got, tt.want)
			}
		})
	}
}

func TestDifference(t *testing.T) {
	tests := []struct {
		name   string
		slice1 []string
		slice2 []string
		want   []string
	}{
		{
			name:   "both nil",
			slice1: nil,
			slice2: nil,
			want:   nil,
		},
		{
			name:   "both empty",
			slice1: []string{},
			slice2: []string{},
			want:   nil,
		},
		{
			name:   "first empty",
			slice1: []string{},
			slice2: []string{"a", "b"},
			want:   []string{"a", "b"},
		},
		{
			name:   "second empty",
			slice1: []string{"a", "b"},
			slice2: []string{},
			want:   []string{"a", "b"},
		},
		{
			name:   "identical slices",
			slice1: []string{"a", "b"},
			slice2: []string{"b", "a"},
			want:   nil,
		},
		{
			name:   "disjoint slices",
			slice1: []string{"a", "b"},
			slice2: []string{"c", "d"},
			want:   []string{"a", "b", "c", "d"},
		},
		{
			name:   "overlapping slices",
			slice1: []string{"a", "b", "c"},
			slice2: []string{"b", "c", "d"},
			want:   []string{"a", "d"},
		},
		{
			name:   "duplicates not in other slice",
			slice1: []string{"a", "a", "b"},
			slice2: []string{"b", "c"},
			want:   []string{"a", "a", "c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Difference(tt.slice1, tt.slice2)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Difference(%v, %v) = %v, want %v", tt.slice1, tt.slice2, got, tt.want)
			}
		})
	}
}

func TestAfter(t *testing.T) {
	tests := []struct {
		name  string
		value string
		delim string
		want  string
	}{
		{
			name:  "single occurrence",
			value: "foo/bar/baz",
			delim: "foo/",
			want:  "bar/baz",
		},
		{
			name:  "multiple occurrences uses last index",
			value: "a/b/c",
			delim: "/",
			want:  "c",
		},
		{
			name:  "delimiter at start",
			value: "@scope/pkg",
			delim: "@",
			want:  "scope/pkg",
		},
		{
			name:  "delimiter at end",
			value: "foo/",
			delim: "/",
			want:  "",
		},
		{
			name:  "delimiter not found",
			value: "foobar",
			delim: "/",
			want:  "",
		},
		{
			name:  "empty delimiter",
			value: "foobar",
			delim: "",
			want:  "",
		},
		{
			name:  "empty value",
			value: "",
			delim: "/",
			want:  "",
		},
		{
			name:  "multi-char delimiter",
			value: "git+https://github.com/org/repo.git@dev",
			delim: ".git@",
			want:  "dev",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := After(tt.value, tt.delim)
			if got != tt.want {
				t.Errorf("After(%q, %q) = %q, want %q", tt.value, tt.delim, got, tt.want)
			}
		})
	}
}

func TestUnion(t *testing.T) {
	tests := []struct {
		name string
		map1 map[string]string
		map2 map[string]string
		want map[string]string
	}{
		{
			name: "both nil",
			map1: nil,
			map2: nil,
			want: map[string]string{},
		},
		{
			name: "first nil",
			map1: nil,
			map2: map[string]string{"a": "1"},
			want: map[string]string{"a": "1"},
		},
		{
			name: "second nil",
			map1: map[string]string{"a": "1"},
			map2: nil,
			want: map[string]string{"a": "1"},
		},
		{
			name: "disjoint maps",
			map1: map[string]string{"a": "1"},
			map2: map[string]string{"b": "2"},
			want: map[string]string{"a": "1", "b": "2"},
		},
		{
			name: "overlapping keys map2 wins",
			map1: map[string]string{"a": "1", "b": "2"},
			map2: map[string]string{"b": "override", "c": "3"},
			want: map[string]string{"a": "1", "b": "override", "c": "3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m1Copy := make(map[string]string, len(tt.map1))
			for k, v := range tt.map1 {
				m1Copy[k] = v
			}
			m2Copy := make(map[string]string, len(tt.map2))
			for k, v := range tt.map2 {
				m2Copy[k] = v
			}

			got := Union(tt.map1, tt.map2)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Union(%v, %v) = %v, want %v", tt.map1, tt.map2, got, tt.want)
			}
			if len(tt.map1) > 0 && !reflect.DeepEqual(tt.map1, m1Copy) {
				t.Errorf("Union mutated map1: got %v, want %v", tt.map1, m1Copy)
			}
			if len(tt.map2) > 0 && !reflect.DeepEqual(tt.map2, m2Copy) {
				t.Errorf("Union mutated map2: got %v, want %v", tt.map2, m2Copy)
			}
		})
	}
}
