package utils

import (
	"fmt"

	"golang.org/x/exp/constraints"
)

type Num interface {
	int64 | float64
}

type Stack[T constraints.Ordered] struct {
	List []T
	K    int
}

func (s *Stack[T]) Enqueue(val T) {
	if len((*s).List) >= s.K {
		s.Dequeue()
	}
	(*s).List = append(s.List, val)
}

func (s *Stack[T]) PeekOldest() T {
	return (*s).List[0]
}

func (s *Stack[T]) PeekNewest() T {
	return (*s).List[len((*s).List)-1]
}

func (s *Stack[T]) Dequeue() (ret T, err error) {
	if len((*s).List) < 1 {
		return ret, fmt.Errorf("no values in stack to dequeue")
	}
	ret = (*s).List[0]
	(*s).List = (*s).List[1:]
	return
}

func (s *Stack[T]) GetList() []T {
	return s.List
}

// Apply f on all items in List
func Mapf[T constraints.Ordered](List []T, f func(T) T) []T {
	newL := make([]T, len(List))
	for i, item := range List {
		newL[i] = f(item)
	}
	return newL
}

// Aggregate items in List using f.
func Foldf[T constraints.Ordered](List []T, f func(T, T) T) T {
	acc := List[0]
	for i := 1; i < len(List); i++ {
		acc = f(acc, List[i])
	}
	return acc
}
