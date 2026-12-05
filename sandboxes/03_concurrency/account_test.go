package concurrency_test

import (
	"testing"

	"github.com/equilibristofgo/gojig/sandboxes/03_concurrency"
)

func TestBankAccountConcurrentOperations(t *testing.T) {
	acc := concurrency.NewBankAccount("acc-123", 1000)

	deposits := []int{10, 20, 30, 40, 50}
	withdrawals := []int{15, 25, 35}

	concurrency.BatchProcess(acc, deposits, withdrawals)

	// Expected: 1000 + (10+20+30+40+50) - (15+25+35) = 1000 + 150 - 75 = 1075
	expected := 1075
	if acc.Balance() != expected {
		t.Errorf("expected final balance %d, got %d", expected, acc.Balance())
	}
}

func BenchmarkBankAccount(b *testing.B) {
	acc := concurrency.NewBankAccount("bench", 100000)
	for i := 0; i < b.N; i++ {
		acc.Deposit(10)
		acc.Withdraw(10)
	}
}

