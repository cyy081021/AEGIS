//go:build !aegis_commission_fixture

package exportcheck

// Normal builds can still open existing reports and replay a pinned order.
const commissionCounterFixture = false
