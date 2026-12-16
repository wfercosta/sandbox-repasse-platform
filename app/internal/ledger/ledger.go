// Package ledger implements exact amounts and splits for the local BRL ledger.
package ledger

import (
	"errors"
	"math"
	"math/bits"
	"sort"
	"time"
)

type Cents int64

var ErrInvalid = errors.New("invalid payment or allocation")
var ErrInsufficient = errors.New("insufficient available funds")
var ErrConflict = errors.New("idempotency key reused with different data")

type Item struct {
	ID     string
	Seller string
	Amount Cents
}
type Payment struct {
	ID          string
	Items       []Item
	Freight     Cents
	Total       Cents
	ProviderRef string     `json:",omitempty"`
	OrderRef    string     `json:",omitempty"`
	ConfirmedAt *time.Time `json:",omitempty"`
}

// Allocate distributes residual cents by largest remainder, then stable ID.
func Allocate(amount Cents, weights map[string]Cents) (map[string]Cents, error) {
	var sum Cents
	for id, w := range weights {
		if id == "" || w < 0 || sum > math.MaxInt64-w {
			return nil, ErrInvalid
		}
		sum += w
	}
	if sum == 0 || amount < 0 {
		return nil, ErrInvalid
	}
	type share struct {
		id        string
		remainder uint64
	}
	shares := make([]share, 0, len(weights))
	result := make(map[string]Cents)
	left := amount
	for id, w := range weights {
		hi, lo := bits.Mul64(uint64(amount), uint64(w))
		q, r := bits.Div64(hi, lo, uint64(sum))
		result[id] = Cents(q)
		left -= Cents(q)
		shares = append(shares, share{id, r})
	}
	sort.Slice(shares, func(i, j int) bool {
		a, b := shares[i], shares[j]
		if a.remainder == b.remainder {
			return a.id < b.id
		}
		return a.remainder > b.remainder
	})
	for _, s := range shares[:left] {
		result[s.id]++
	}
	return result, nil
}

func (p Payment) Validate() error {
	_, err := p.sellerWeights()
	return err
}

func (p Payment) sellerWeights() (map[string]map[string]Cents, error) {
	if p.ID == "" || p.Freight < 0 || p.Total <= p.Freight {
		return nil, ErrInvalid
	}
	remaining := p.Total - p.Freight
	sellers := map[string]map[string]Cents{}
	seen := map[string]bool{}
	for _, item := range p.Items {
		if item.ID == "" || item.Amount <= 0 || item.Amount > remaining || item.Seller == "" || seen[item.ID] {
			return nil, ErrInvalid
		}
		seen[item.ID] = true
		remaining -= item.Amount
		if sellers[item.Seller] == nil {
			sellers[item.Seller] = map[string]Cents{}
		}
		sellers[item.Seller][item.ID] = item.Amount
	}
	if remaining != 0 {
		return nil, ErrInvalid
	}
	return sellers, nil
}

// Fees applies the original 12% rule used in the exercise.
func (p Payment) Fees() (map[string]Cents, error) {
	return p.fees(func(_ string, gross Cents) (Cents, error) {
		return gross/100*12 + (gross%100*12+50)/100, nil
	})
}

// FeesWithRates rounds the seller subtotal once and allocates it to items.
func (p Payment) FeesWithRates(rates map[string]CommissionRate) (map[string]Cents, error) {
	return p.fees(func(seller string, gross Cents) (Cents, error) {
		rate, ok := rates[seller]
		if !ok {
			return 0, ErrInvalid
		}
		return rate.round(gross)
	})
}

func (p Payment) fees(calculate func(string, Cents) (Cents, error)) (map[string]Cents, error) {
	sellers, err := p.sellerWeights()
	if err != nil {
		return nil, err
	}
	fees := map[string]Cents{}
	for seller, weights := range sellers {
		var total Cents
		for _, v := range weights {
			total += v
		}
		fee, err := calculate(seller, total)
		if err != nil {
			return nil, err
		}
		byItem, err := Allocate(fee, weights)
		if err != nil {
			return nil, err
		}
		for id, v := range byItem {
			fees[id] = v
		}
	}
	return fees, nil
}

func Eligible(delivered, reconciled, now time.Time) bool {
	date := EligibilityDate(delivered, reconciled)
	return !date.IsZero() && !now.Before(date)
}

const deliveryWindow = 7 * 24 * time.Hour

func InRefundWindow(delivered, requested time.Time) bool {
	return !requested.IsZero() && (delivered.IsZero() || !requested.After(delivered.Add(deliveryWindow)))
}

func EligibilityDate(delivered, reconciled time.Time) time.Time {
	if delivered.IsZero() || reconciled.IsZero() {
		return time.Time{}
	}
	afterDelivery := delivered.Add(deliveryWindow)
	if reconciled.After(afterDelivery) {
		return reconciled
	}
	return afterDelivery
}

func Account(seller, kind string) string { return "VENDEDOR:" + seller + ":" + kind }
