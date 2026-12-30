package database

import (
	"context"
	"encoding/json"
	"errors"

	v3 "github.com/exoscale/egoscale/v3"
)

func getKafkaService(ctx context.Context, client *v3.Client, name string) (*v3.DBAASServiceKafka, error) {
	service, err := client.GetDBAASServiceKafka(ctx, name)
	if err != nil {
		return nil, err
	}
	if service == nil || service.State == "" {
		return nil, errors.New("kafka service response has no state")
	}
	return service, nil
}

func getKafkaSettingsSchema(ctx context.Context, client *v3.Client) (*v3.GetDBAASSettingsKafkaResponseSettings, error) {
	schema, err := client.GetDBAASSettingsKafka(ctx)
	if err != nil {
		return nil, err
	}
	if schema.Settings == nil {
		return &v3.GetDBAASSettingsKafkaResponseSettings{}, nil
	}
	return schema.Settings, nil
}

func validateKafkaSettings(in string, schema, value any) error {
	if _, err := validateSettings(in, schema); err != nil {
		return err
	}
	return json.Unmarshal([]byte(in), value)
}

func kafkaURI(uri string) (*string, error) {
	if uri == "" {
		return nil, nil
	}
	return uriWitoutCreds(&uri)
}
