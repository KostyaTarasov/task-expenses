package domain

type StartingBalances struct {
	Opening  *Opening
	Accounts []CreateAccount
	Deposits []CreateDeposit
}
