package workflow

import (
	"encoding/json"
	"math/big"
)

// Condition is an optional predicate on an edge whose trigger already matched.
type Condition struct {
	Ref   string `json:"ref"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

func (v *Values) Evaluate(c *Condition) (bool, error) {
	if c == nil {
		return true, nil
	}
	if c.Op != "eq" && c.Op != "ne" {
		return false, ErrInvalid
	}
	value, err := v.Resolve(c.Ref)
	if err != nil {
		return false, err
	}
	left, err := scalar(value)
	if err != nil {
		return false, err
	}
	right, err := scalar(c.Value)
	if err != nil {
		return false, err
	}
	equal := left == right
	if n, ok := left.(*big.Rat); ok {
		other, numeric := right.(*big.Rat)
		equal = numeric && n.Cmp(other) == 0
	}
	return equal == (c.Op == "eq"), nil
}

// Compare JSON numbers by value without rounding json.Number through float64.
func scalar(value any) (any, error) {
	switch value.(type) {
	case nil, string, bool:
		return value, nil
	case json.Number, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		encoded, err := json.Marshal(value)
		if err == nil {
			if n, ok := new(big.Rat).SetString(string(encoded)); ok {
				return n, nil
			}
		}
	}
	return nil, ErrInvalid
}
