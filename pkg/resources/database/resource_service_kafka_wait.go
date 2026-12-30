package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	v3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
)

func waitKafkaOperation(ctx context.Context, client *v3.Client, operation *v3.Operation) error {
	if operation == nil || operation.State == "" {
		return errors.New("kafka operation has no state")
	}
	if operation.State == v3.OperationStatePending && operation.ID == "" {
		return errors.New("kafka operation has no ID")
	}
	return utils.Wait(ctx, client)(operation, nil)
}

func waitKafkaService(ctx context.Context, client *v3.Client, name, version string) (*v3.DBAASServiceKafka, error) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		service, err := getKafkaService(ctx, client, name)
		if err != nil {
			return nil, err
		}
		if service.State == v3.EnumServiceStatePoweroff {
			return nil, fmt.Errorf("unexpected Kafka service state: %s", service.State)
		}
		if service.State == v3.EnumServiceStateRunning && (version == "" || service.Version == version || strings.HasPrefix(service.Version, version+".")) {
			return service, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}
