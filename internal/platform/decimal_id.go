package platform

import "strconv"

// DecimalID accepts the canonical positive int8 representation used by Core-A JSON requests.
type DecimalID int64

func (id *DecimalID) UnmarshalJSON(data []byte) error {
	if len(data) < 3 || len(data) > 21 || data[0] != '"' || data[len(data)-1] != '"' || data[1] < '1' || data[1] > '9' {
		return ErrInvalid
	}
	for _, ch := range data[2 : len(data)-1] {
		if ch < '0' || ch > '9' {
			return ErrInvalid
		}
	}
	value, err := strconv.ParseInt(string(data[1:len(data)-1]), 10, 64)
	if err != nil {
		return ErrInvalid
	}
	*id = DecimalID(value)
	return nil
}
