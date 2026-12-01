package models

import (
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
)

type LMSState int
type LMSWeight float64

const (
	INIT LMSState = iota
	NORMAL
	STANDALONE
)

type PieceWiseLinearApproximation struct {
	Y       *utils.Stack[float64]
	Eps     float64
	StartAt int
	L       int
	A       float64
	B       float64
	Updated bool
}

func (model *PieceWiseLinearApproximation) SetUpdated(updated bool) {
	model.Updated = updated
}

func (model *PieceWiseLinearApproximation) SetEps(eps float64) {
	model.Eps = eps
}

func (model *PieceWiseLinearApproximation) PredictValue(t int) float64 {
	// If CSP receives update, give "real" value to Prometheus
	if model.Updated {
		model.Updated = false
		return model.Y.PeekNewest()
	}
	// Else, predict
	return model.A*float64(t) + model.B
}

func (model *PieceWiseLinearApproximation) fitLine(currentRound int) {
	x := make([]float64, model.L)
	for i := currentRound - model.L + 1; i < currentRound+1; i++ {
		x[i-(currentRound-model.L+1)] = float64(i)
	}
	cov := Covariance(x, model.Y.GetList())
	variance := Variance(x)
	model.A = cov / variance
	model.B = Mean(model.Y.GetList()) - model.A*Mean(x) //or is it X - aY?
}

func (model *PieceWiseLinearApproximation) UpdateModel(currentRound int, cache []float64) {
	// replaces Y values with cache values
	for _, newVal := range cache {
		model.Y.Enqueue(newVal)
	}

	if currentRound >= model.L {
		model.fitLine(currentRound)
	}
}

func (model *PieceWiseLinearApproximation) IsWarmingUp(round int) bool {
	if round > model.StartAt {
		return false
	}
	return true
}

func (model *PieceWiseLinearApproximation) GenerateMessage(name string, cache []float64) proto.MetricUpdate {
	return proto.MetricUpdate{Name: name, Cache: cache}
}

func (model *PieceWiseLinearApproximation) GetEps() float64 {
	return model.Eps
}

func NewPLA(eps float64, length int) Model {
	return &PieceWiseLinearApproximation{
		Y: &utils.Stack[float64]{
			List: []float64{},
			K:    length,
		},
		StartAt: length,
		Eps:     eps,
		L:       length,
		A:       0.0,
		B:       0.0,
		Updated: false,
	}
}
