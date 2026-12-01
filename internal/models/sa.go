package models

import (
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
)

type SimpleApproximation struct {
	LastValue float64
	Eps       float64
}

func (model *SimpleApproximation) SetEps(eps float64) {
	model.Eps = eps
}

func (model *SimpleApproximation) PredictValue(t int) float64 {
	return model.LastValue
}

func (model *SimpleApproximation) GetEps() float64 {
	return model.Eps
}

func (model *SimpleApproximation) UpdateModel(round int, cache []float64) {
	model.LastValue = cache[len(cache)-1]
}

func (model *SimpleApproximation) IsWarmingUp(round int) bool {
	return false
}

func (model *SimpleApproximation) SetUpdated(updated bool) {
}

func NewSA(eps float64, len int) Model {
	return &SimpleApproximation{
		Eps: eps,
	}
}

func (model *SimpleApproximation) GenerateMessage(name string, cache []float64) proto.MetricUpdate {
	return proto.MetricUpdate{Name: name, Cache: []float64{model.LastValue}}
}
