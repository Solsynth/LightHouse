// Package perks defines the permission keys that carry account perk state.
// Perk levels live in ordinary permission nodes (integer values) so every
// service can read them from Stargate's permission service instead of a
// denormalized account field.
package perks

import (
	"context"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

const (
	// LevelPermissionKey holds the account's effective perk level as an
	// integer permission-node value.
	LevelPermissionKey = "perks.level"
	// SubscriptionPermissionKey holds whether an account has an active
	// perk-bearing subscription.
	SubscriptionPermissionKey = "perks.subscription"
)

// LevelFromValue extracts an integer level from a permission node value.
// Numeric values are rounded down; a boolean true is level 0 (present but no
// tier), and a missing/null value is 0.
func LevelFromValue(value *structpb.Value) int {
	if value == nil {
		return 0
	}
	switch kind := value.Kind.(type) {
	case *structpb.Value_NumberValue:
		if math.IsNaN(kind.NumberValue) || math.IsInf(kind.NumberValue, 0) {
			return 0
		}
		return int(kind.NumberValue)
	case *structpb.Value_BoolValue:
		if kind.BoolValue {
			return 0
		}
	}
	return 0
}

// Level queries Stargate for an account's effective perk level permission node.
// Missing nodes answer 0. A nil client or blank account id also answers 0.
func Level(ctx context.Context, client gen.DyPermissionServiceClient, accountID string) (int, error) {
	accountID = strings.TrimSpace(accountID)
	if client == nil || accountID == "" {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	response, err := client.GetPermission(ctx, &gen.DyGetPermissionRequest{
		Actor: accountID,
		Key:   LevelPermissionKey,
	})
	if err != nil {
		return 0, err
	}
	if response == nil {
		return 0, nil
	}
	return LevelFromValue(response.GetValue()), nil
}

// HasSubscription queries Stargate for the subscription permission node.
func HasSubscription(ctx context.Context, client gen.DyPermissionServiceClient, accountID string) (bool, error) {
	accountID = strings.TrimSpace(accountID)
	if client == nil || accountID == "" {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	response, err := client.GetPermission(ctx, &gen.DyGetPermissionRequest{
		Actor: accountID,
		Key:   SubscriptionPermissionKey,
	})
	if err != nil {
		return false, err
	}
	if response == nil || response.GetValue() == nil {
		return false, nil
	}
	switch kind := response.GetValue().Kind.(type) {
	case *structpb.Value_BoolValue:
		return kind.BoolValue, nil
	case *structpb.Value_NumberValue:
		return kind.NumberValue != 0, nil
	}
	return false, nil
}
