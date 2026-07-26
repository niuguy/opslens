package checkout

import "fmt"

// PaymentClient documents the small seam used by the checkout workflow.
type PaymentClient interface {
	Charge(orderID string) error
}

func CompleteOrder(client PaymentClient, orderID string) error {
	if err := client.Charge(orderID); err != nil {
		return fmt.Errorf("payment connection failed for order %s: %w", orderID, err)
	}
	return nil
}
