package concurrency

import (
	"sync"
	"sync/atomic"
)

// BankAccount manages balance with concurrent deposit and withdrawal operations
type BankAccount struct {
	id      string
	balance int32 // Use int32 instead of int for atomic operations
}

func NewBankAccount(id string, initialBalance int) *BankAccount {
	return &BankAccount{
		id:      id,
		balance: int32(initialBalance),
	}
}

// Deposit adds money to the account
func (a *BankAccount) Deposit(amount int) {
	atomic.AddInt32(&a.balance, int32(amount))
}

// Withdraw subtracts money if available
func (a *BankAccount) Withdraw(amount int) bool {
	for {
		current := atomic.LoadInt32(&a.balance)
		newBalance := current - int32(amount)
		if newBalance < 0 {
			return false
		}
		if atomic.CompareAndSwapInt32(&a.balance, current, newBalance) {
			return true
		}
	}
}

// Balance returns current balance
func (a *BankAccount) Balance() int {
	return int(a.balance)
}

// BatchProcess simulates concurrent transactions from multiple workers
func BatchProcess(account *BankAccount, deposits []int, withdrawals []int) {
	var wg sync.WaitGroup

	for _, d := range deposits {
		wg.Add(1)
		go func(amt int) {
			defer wg.Done()
			account.Deposit(amt)
		}(d)
	}

	for _, w := range withdrawals {
		wg.Add(1)
		go func(amt int) {
			defer wg.Done()
			account.Withdraw(amt)
		}(w)
	}

	wg.Wait()
}
