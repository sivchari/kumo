package ecs

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

const errIncompatibleFargate = "Task definition does not support launch_type FARGATE."

// fargateSizes are the memory sizes, in MiB, that Fargate takes for a number of
// CPU units: from min to max in steps, or those listed.
var fargateSizes = map[int]struct {
	min, max, step int
	listed         []int
}{
	256:   {listed: []int{512, 1024, 2048}},
	512:   {min: 1024, max: 4096, step: 1024},
	1024:  {min: 2048, max: 8192, step: 1024},
	2048:  {min: 4096, max: 16384, step: 1024},
	4096:  {min: 8192, max: 30720, step: 1024},
	8192:  {min: 16384, max: 61440, step: 4096},
	16384: {min: 32768, max: 122880, step: 8192},
	32768: {listed: []int{61440, 122880, 249856}},
}

// checkFargate fails if Fargate cannot run tasks of the task definition.
func checkFargate(td *TaskDefinition) error {
	if td.NetworkMode != networkModeAwsvpc {
		return &Error{Code: errClient, Message: "Fargate only supports network mode 'awsvpc'."}
	}

	// The sizes are integers once the task definition is complete.
	cpu, cpuErr := strconv.Atoi(td.CPU)
	memory, memoryErr := strconv.Atoi(td.Memory)

	if cpuErr != nil || memoryErr != nil {
		return &Error{Code: errClient, Message: "Fargate requires that 'cpu' and 'memory' be defined at the task level."}
	}

	size := fargateSizes[cpu]
	if slices.Contains(size.listed, memory) ||
		(size.step > 0 && memory >= size.min && memory <= size.max && memory%size.step == 0) {
		return nil
	}

	return &Error{Code: errClient, Message: "No Fargate configuration exists for given values."}
}

// strategyItem is one capacity provider of a strategy.
type strategyItem struct {
	CapacityProvider string `json:"capacityProvider"`
}

// strategyItems returns the items of a capacity provider strategy. One that
// cannot be read has none.
func strategyItems(strategy json.RawMessage) []strategyItem {
	var items []strategyItem
	if len(strategy) == 0 || json.Unmarshal(strategy, &items) != nil {
		return nil
	}

	return items
}

// onFargate reports whether a launch type or a capacity provider strategy asks
// for Fargate.
func onFargate(launchType string, strategy json.RawMessage) bool {
	return launchType == launchTypeFargate || slices.ContainsFunc(strategyItems(strategy), func(item strategyItem) bool {
		return strings.HasPrefix(item.CapacityProvider, launchTypeFargate)
	})
}
