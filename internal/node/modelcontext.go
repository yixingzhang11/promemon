package node

import (
	"math"
	"slices"

	"github.com/AlbinHal/prometheus-in-practice/internal/models"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
)

type ModelContext struct {
	dynamicEps       bool
	p                float64 //percent
	eps              float64
	min              float64
	max              float64
	dynamicEpsBuffer utils.Stack[float64]
	cache            utils.Stack[float64]
	Model            models.Model
	multiplier       int
}

func NewModelContext(dynEpsBufferSize int, dynamicEps bool, eps float64, p float64, cacheLength int, modelGen models.ModelGenerator, multiplier int) *ModelContext {
	return &ModelContext{
		dynamicEps: dynamicEps,
		min:        math.MaxFloat64,
		max:        math.SmallestNonzeroFloat64,
		p:          p,
		multiplier: multiplier,
		cache: utils.Stack[float64]{
			List: []float64{},
			K:    cacheLength,
		},
		Model: modelGen(eps, cacheLength),
		dynamicEpsBuffer: utils.Stack[float64]{
			List: []float64{},
			K:    dynEpsBufferSize,
		},
	}
}

func (c *ModelContext) AddValToCache(val float64) {
	c.cache.Enqueue(val)
	c.dynamicEpsBuffer.Enqueue(val)
	c.min = slices.Min(c.dynamicEpsBuffer.GetList())
	c.max = slices.Max(c.dynamicEpsBuffer.GetList())
	//if val > c.max {
	//	c.max = val
	//}
	//if val < c.min {
	//	c.min = val
	//}
	if c.dynamicEps {
		eps := c.p * math.Abs(c.max-c.min)
		c.Model.SetEps(eps)
	}
}

func (c *ModelContext) UpdateModelContext(round int) {
	if c.dynamicEps {
		eps := c.p * math.Abs(c.max-c.min)
		//eps := c.p * models.Variance(c.dynamicEpsBuffer.GetList())
		c.Model.SetEps(eps)
		// #TODO: save dynamic epsilon for plots
	}
	c.Model.UpdateModel(round, c.cache.GetList())
}
