package models

import (
	"fmt"
	"math"
	"strings"

	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
)

type ModelGenerator func(eps float64, len int) Model

type Model interface {
	PredictValue(t int) float64
	UpdateModel(round int, cache []float64)
	IsWarmingUp(round int) bool
	GenerateMessage(name string, cache []float64) proto.MetricUpdate
	GetEps() float64
	SetEps(eps float64)
	SetUpdated(updated bool)
}

func GetModelGenerator(model string) (ModelGenerator, error) {
	switch strings.ToLower(model) {
	case "pla":
		return NewPLA, nil
	case "sa":
		return NewSA, nil
	}
	return nil, fmt.Errorf("unsupported model: %s", model)
}

func Mean(arr []float64) float64 {
	sum := utils.Foldf(arr, func(a float64, b float64) float64 { return a + b })
	return sum / float64(len(arr))
}

func Variance(arr []float64) float64 {
	xHat := Mean(arr)
	subMean := utils.Mapf(arr, func(xi float64) float64 { return math.Pow(xi-xHat, 2) })
	sum := utils.Foldf(subMean, func(a float64, b float64) float64 { return a + b })
	return sum / float64(len(arr)-1)
}

func Covariance(x []float64, y []float64) float64 {
	if len(x) != len(y) {
		fmt.Println("OOPS, Covariance: different size on input arrays.")
	}

	xHat := Mean(x)
	yHat := Mean(y)
	length := len(x)
	var sum float64
	x_submean := make([]float64, length)
	y_submean := make([]float64, length)

	for i := 0; i < len(x); i++ {
		x_submean[i] = x[i] - xHat
	}
	//fmt.Println("x_submean", x_submean)

	for i := 0; i < len(y); i++ {
		y_submean[i] = y[i] - yHat
	}
	//fmt.Println("y_submean", y_submean)

	for i := 0; i < length; i++ {
		sum += x_submean[i] * y_submean[i]
	}

	//fmt.Println("sum", sum)
	return sum / (float64(length) - 1) // sample covariance btw
}
