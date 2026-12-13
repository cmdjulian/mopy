package utils

import "strings"

func RemoveDuplicate(array []string) []string {
	if len(array) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(array))
	cleared := make([]string, 0, len(array))
	for _, x := range array {
		if _, ok := seen[x]; !ok {
			seen[x] = struct{}{}
			cleared = append(cleared, x)
		}
	}
	return cleared
}

func Difference(slice1 []string, slice2 []string) []string {
	var diff []string

	// Loop two times, first to find slice1 strings not in slice2,
	// second loop to find slice2 strings not in slice1
	for i := 0; i < 2; i++ {
		for _, s1 := range slice1 {
			found := false
			for _, s2 := range slice2 {
				if s1 == s2 {
					found = true
					break
				}
			}
			// String not found. We add it to return slice
			if !found {
				diff = append(diff, s1)
			}
		}
		// Swap the slices, only if it was the first loop
		if i == 0 {
			slice1, slice2 = slice2, slice1
		}
	}

	return diff
}

func After(value string, a string) string {
	// Get substring after a string.
	pos := strings.LastIndex(value, a)
	if pos == -1 {
		return ""
	}
	adjustedPos := pos + len(a)
	if adjustedPos >= len(value) {
		return ""
	}
	return value[adjustedPos:len(value)]
}

func Union(map1 map[string]string, map2 map[string]string) map[string]string {
	m := make(map[string]string)

	for key, value := range map1 {
		m[key] = value
	}

	for key, value := range map2 {
		m[key] = value
	}

	return m
}
