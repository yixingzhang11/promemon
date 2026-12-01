package models

import (
	"fmt"
	"math"

	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
)

type LeastMeanSquare struct {
	Readings     *utils.Stack[float64]
	State        LMSState
	Weights      []float64
	Eps          float64
	StepSize     float64
	FilterLength int
}

func (model *LeastMeanSquare) UpdateModel(round int, cache []float64) {
	//TODO implement me
	panic("implement me")
}

func (model *LeastMeanSquare) IsWarmingUp() bool {
	//TODO implement me
	panic("implement me")
}

func (model *LeastMeanSquare) GenerateMessage(name string) proto.MetricUpdate {
	//TODO implement me
	panic("implement me")
}

func (model *LeastMeanSquare) GetEps() float64 {
	//TODO implement me
	panic("implement me")
}

func (model *LeastMeanSquare) SetEps(eps float64) {
	//TODO implement me
	panic("implement me")
}

func (model *LeastMeanSquare) PredictValue(t int) (vtHat float64) {
	readings := model.Readings.GetList()
	for j := 1; j < model.Readings.K; j++ {
		vtHat += model.Weights[j] * readings[len(readings)-1-j]
	}
	fmt.Println("Current model reading:", model.Readings.PeekNewest())
	fmt.Println("vtHat predicted:", vtHat)
	if model.State != STANDALONE { // "weight adaptation can be omitted"
		trueVal := model.Readings.PeekNewest()
		errorSignal := model.computeError(vtHat)
		if math.Abs(errorSignal) > model.Eps {
			model.ComputeStepsize()
			model.Weights = model.ComputeWeights(trueVal, errorSignal)
			fmt.Println("Updating weights")
		}
	} else { // model.State == STANDALONE
		model.Readings.Enqueue(vtHat) // "the filter is supplied with the predicted value"
	}
	fmt.Println("Errorsignal: ", model.computeError(vtHat))
	fmt.Println()
	return vtHat
}

func (model *LeastMeanSquare) ComputeWeights(trueValue float64, errorSignal float64) (updatedWeights []float64) {
	// new weights = weights + stepsize * actual value * error signal
	var newWeight float64

	for _, w := range model.Weights {
		newWeight = w + model.StepSize*trueValue*errorSignal
		updatedWeights = append(updatedWeights, newWeight)
	}
	return updatedWeights
}

func (model *LeastMeanSquare) computeError(vtHat float64) float64 {
	return model.Readings.PeekNewest() - vtHat
}

func (model *LeastMeanSquare) ComputeStepsize() {
	var vk float64
	for _, vt := range model.Readings.GetList() {
		vk += vt * vt
	}
	vk = vk / float64(model.FilterLength)
	model.StepSize = (1.0 / vk) / 100.0
}

func (model *LeastMeanSquare) ThresholdBroken(newValue float64) bool {
	//if b := math.Abs(newValue-model.LastValue) > model.Eps; b {
	//	return true
	//}
	return false
}
