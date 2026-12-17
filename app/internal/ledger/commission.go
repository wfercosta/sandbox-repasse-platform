package ledger

import (
	"encoding/json"
	"math/big"
	"strings"
)

type CommissionRate struct {
	fraction *big.Rat
}

// ParseCommissionPercent parses a JSON number in percentage units. For
// example, 12.5 represents one eighth of the seller's gross amount.
func ParseCommissionPercent(value string) (CommissionRate, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 || value[0] < '0' || value[0] > '9' || !json.Valid([]byte(value)) {
		return CommissionRate{}, ErrInvalid
	}
	rate, ok := new(big.Rat).SetString(value)
	hundred := big.NewRat(100, 1)
	if !ok || rate.Sign() < 0 || rate.Cmp(hundred) > 0 {
		return CommissionRate{}, ErrInvalid
	}
	return CommissionRate{fraction: rate.Quo(rate, hundred)}, nil
}

func (r CommissionRate) round(gross Cents) (Cents, error) {
	if r.fraction == nil || gross < 0 {
		return 0, ErrInvalid
	}
	fee := new(big.Rat).Mul(r.fraction, big.NewRat(int64(gross), 1))
	fee.Add(fee, big.NewRat(1, 2))
	amount := new(big.Int).Quo(fee.Num(), fee.Denom())
	if !amount.IsInt64() {
		return 0, ErrInvalid
	}
	return Cents(amount.Int64()), nil
}
