package database

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	v3 "github.com/exoscale/egoscale/v3"
)

// Raw settings and optional pointers preserve zeroes, unknown settings and omitted fields.
type kafkaCreateRequest struct {
	v3.CreateDBAASServiceKafkaRequest
	Version                *string         `json:"version,omitempty"`
	IpFilter               *[]string       `json:"ip-filter,omitempty"`
	KafkaSettings          *map[string]any `json:"kafka-settings,omitempty"`
	KafkaConnectSettings   *map[string]any `json:"kafka-connect-settings,omitempty"`
	KafkaRestSettings      *map[string]any `json:"kafka-rest-settings,omitempty"`
	SchemaRegistrySettings *map[string]any `json:"schema-registry-settings,omitempty"`
}

type kafkaUpdateRequest struct {
	v3.UpdateDBAASServiceKafkaRequest
	Plan                   *string         `json:"plan,omitempty"`
	Version                *string         `json:"version,omitempty"`
	IpFilter               *[]string       `json:"ip-filter,omitempty"`
	KafkaSettings          *map[string]any `json:"kafka-settings,omitempty"`
	KafkaConnectSettings   *map[string]any `json:"kafka-connect-settings,omitempty"`
	KafkaRestSettings      *map[string]any `json:"kafka-rest-settings,omitempty"`
	SchemaRegistrySettings *map[string]any `json:"schema-registry-settings,omitempty"`
}

type kafkaService struct {
	v3.DBAASServiceKafka
	URI                    *string         `json:"uri,omitempty"`
	KafkaSettings          *map[string]any `json:"kafka-settings,omitempty"`
	KafkaConnectSettings   *map[string]any `json:"kafka-connect-settings,omitempty"`
	KafkaRestSettings      *map[string]any `json:"kafka-rest-settings,omitempty"`
	SchemaRegistrySettings *map[string]any `json:"schema-registry-settings,omitempty"`
}

func requestKafka(ctx context.Context, client *v3.Client, method, name string, payload, response any) error {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	reply, err := client.RawJSONRequest(ctx, method, "/dbaas-kafka/"+url.PathEscape(name), body)
	if err != nil {
		return err
	}
	return json.Unmarshal(reply, response)
}

func getKafkaService(ctx context.Context, client *v3.Client, name string) (*kafkaService, error) {
	var service *kafkaService
	if err := requestKafka(ctx, client, http.MethodGet, name, nil, &service); err != nil {
		return nil, err
	}
	if service == nil {
		return nil, errors.New("kafka service response is null")
	}
	return service, nil
}

func getKafkaSettingsSchema(ctx context.Context, client *v3.Client) (map[string]any, error) {
	body, err := client.RawJSONRequest(ctx, http.MethodGet, "/dbaas-settings-kafka", nil)
	if err != nil {
		return nil, err
	}
	var schema struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(body, &schema); err != nil {
		return nil, err
	}
	return schema.Settings, nil
}
