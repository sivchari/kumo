package eventbridge

import (
	"fmt"
	"unicode/utf8"

	"github.com/sivchari/kumo/internal/eventpattern"
)

const errInvalidEventPattern = "InvalidEventPatternException"

const (
	// maxEventPatternLength is the longest EventPattern PutRule takes.
	maxEventPatternLength = 4096
	// maxOrCombinations bounds the product of the sizes of the $or lists.
	maxOrCombinations = 1000
)

// validateEventPattern checks that PutRule can accept an EventPattern, and
// returns an InvalidEventPatternException otherwise. Matching does not depend
// on it, so that a rule stored before a check existed keeps working.
func validateEventPattern(pattern string) error {
	if err := checkEventPattern(pattern); err != nil {
		return &ServiceError{Code: errInvalidEventPattern, Message: "Event pattern is not valid. Reason: " + err.Error()}
	}

	return nil
}

func checkEventPattern(pattern string) error {
	if utf8.RuneCountInString(pattern) > maxEventPatternLength {
		return fmt.Errorf("the pattern is longer than %d characters", maxEventPatternLength)
	}

	root, err := eventpattern.Parse(pattern)
	if err != nil {
		return fmt.Errorf("%w", err)
	}

	combinations := 1

	return checkObject(root, &combinations)
}

// checkObject checks a pattern object. combinations accumulates the number of
// rules that the $or lists expand to.
func checkObject(object map[string]any, combinations *int) error {
	if len(object) == 0 {
		return eventpattern.ErrEmptyObject
	}

	for name, condition := range object {
		if name == eventpattern.OrOperator {
			if alternatives, ok := eventpattern.OrAlternatives(condition); ok {
				if err := checkOr(alternatives, combinations); err != nil {
					return err
				}

				continue
			}
		}

		if err := checkCondition(condition, combinations); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}

	return nil
}

func checkOr(alternatives []map[string]any, combinations *int) error {
	*combinations *= len(alternatives)
	if *combinations > maxOrCombinations {
		return fmt.Errorf("$or results in more than %d rule combinations", maxOrCombinations)
	}

	for _, alternative := range alternatives {
		if err := checkObject(alternative, combinations); err != nil {
			return err
		}
	}

	return nil
}

// checkCondition checks a nested pattern or the array of values of a field.
func checkCondition(condition any, combinations *int) error {
	switch condition := condition.(type) {
	case map[string]any:
		return checkObject(condition, combinations)
	case []any:
		if len(condition) == 0 {
			return eventpattern.ErrEmptyArray
		}

		for _, element := range condition {
			if err := eventpattern.CheckElement(element); err != nil {
				return fmt.Errorf("%w", err)
			}
		}

		return nil
	}

	return eventpattern.ErrNotContainer
}
