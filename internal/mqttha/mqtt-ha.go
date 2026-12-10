// Package mqttha publishes Home Assistant MQTT discovery and sensor state messages.
package mqttha

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gonzalop/mq"
)

// Publish options for retain and topic aliasing.
const (
	NoRetain     = false
	Retain       = true
	NoTopicAlias = false
	TopicAlias   = true
)

// Client wraps an MQTT v5 client for Home Assistant publishing.
type Client struct {
	client *mq.Client
}

// Connect connects to the given MQTT instance.
func Connect(host, user, password string) (*Client, error) {
	client, err := mq.Dial(host,
		mq.WithCredentials(user, password),
		mq.WithProtocolVersion(mq.ProtocolV50),
		mq.WithKeepAlive(30*time.Second),
		mq.WithTopicAliasMaximum(400),
		mq.WithLogger(slog.Default()),
	)
	if err != nil {
		return nil, err
	}

	return &Client{client}, nil
}

// haAliases contains the short abbreviations for Home Assistant discovery keys.
// This map only includes the keys that are actually used by Wombatt.
var haAliases = map[string]string{
	"device":                      "dev",
	"device_class":                "dev_cla",
	"icon":                        "ic",
	"identifiers":                 "ids",
	"model":                       "mdl",
	"state_class":                 "stat_cla",
	"state_topic":                 "stat_t",
	"suggested_display_precision": "sug_dsp_prc",
	"unique_id":                   "uniq_id",
	"unit_of_measurement":         "unit_of_meas",
	"value_template":              "val_tpl",
}

// compactMap recursively replaces long-form HA keys with their abbreviations.
func compactMap(data map[string]any) map[string]any {
	compact := make(map[string]any, len(data))

	for k, v := range data {
		key := k
		if alias, ok := haAliases[k]; ok {
			key = alias
		}

		switch val := v.(type) {
		case map[string]any:
			// Recurse into nested maps (like the "device" object)
			compact[key] = compactMap(val)
		default:
			compact[key] = val
		}
	}

	return compact
}

// PublishMap will publish a JSON encoded map to the given topic.
func (c *Client) PublishMap(ctx context.Context, topic string, data map[string]any, retain bool, useTopicAlias bool) error {
	j, err := json.Marshal(data)
	if err != nil {
		return err
	}
	opts := []mq.PublishOption{
		mq.WithRetain(retain),
	}
	if useTopicAlias {
		opts = append(opts, mq.WithAlias())
	}

	pubCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	token := c.client.Publish(pubCtx, topic, j, opts...)
	return token.Wait(pubCtx)
}

var invalidKeyChars = regexp.MustCompile(`[^A-Za-z0-9_]+`)

// Key turns a field name into a key usable in MQTT topics and unique ids,
// e.g. "DC/DC Temperature (C)" -> "DC_DC_Temperature_C".
func Key(name string) string {
	return strings.Trim(invalidKeyChars.ReplaceAllString(name, "_"), "_")
}

var jinjaQuoteReplacer = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

// DiscoveryConfig returns the Home Assistant discovery config for one struct
// field, as described by the field info from common.TraverseStruct.
func DiscoveryConfig(info map[string]string, stateTopic, uniqueID string, device map[string]any) map[string]any {
	name := info["name"]
	config := map[string]any{
		"has_entity_name":   true,
		"state_topic":       stateTopic,
		"name":              strings.ReplaceAll(name, "_", " "),
		"default_entity_id": "sensor." + strings.ToLower(uniqueID),
		"unique_id":         uniqueID,
		"value_template":    fmt.Sprintf("{{ value_json['%s'] }}", jinjaQuoteReplacer.Replace(name)),
		"device":            device,
	}
	if dclass := info["dclass"]; dclass != "" {
		config["device_class"] = dclass
	}
	if unit := info["unit"]; unit != "" {
		config["unit_of_measurement"] = unit
		config["state_class"] = "measurement"
	}
	if icon := info["icon"]; icon != "" {
		config["icon"] = icon
	}
	if num, err := strconv.Atoi(info["precision"]); err == nil {
		config["suggested_display_precision"] = num
	}
	return config
}

// PublishDiscovery publishes a JSON encoded map to the given topic, compacting the keys.
func (c *Client) PublishDiscovery(ctx context.Context, topic string, data map[string]any) error {
	compactData := compactMap(data)
	return c.PublishMap(ctx, topic, compactData, Retain, NoTopicAlias)
}

// Disconnect closes the MQTT connection within timeout.
func (c *Client) Disconnect(timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = c.client.Disconnect(ctx)
}
