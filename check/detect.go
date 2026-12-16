package check

import (
	"fmt"
	"regexp"
	"strings"
)

var versionRe = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.\d+)?`)

// majorMinor reads "2.1" from a message's version field ("2.1.0").
func majorMinor(v string) (string, bool) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return "", false
	}
	return m[1] + "." + m[2], true
}

// TopicFromMQTT reads the topic from an MQTT topic name such as
// "uagv/v2/acme/0001/order".
func TopicFromMQTT(name string) string {
	i := strings.LastIndex(name, "/")
	return canonicalTopic(name[i+1:])
}

var topicAliases = map[string]string{
	"order": "order", "instantactions": "instantActions", "state": "state",
	"visualization": "visualization", "connection": "connection",
	"factsheet": "factsheet", "responses": "responses", "zoneset": "zoneSet",
}

func canonicalTopic(s string) string {
	return topicAliases[strings.ToLower(strings.TrimSpace(s))]
}

// detectTopic guesses the topic from the keys a message carries.
func detectTopic(m map[string]any) (string, error) {
	has := func(k string) bool { _, ok := m[k]; return ok }
	switch {
	case has("nodes") || has("edges"):
		return "order", nil
	case has("connectionState"):
		return "connection", nil
	case has("typeSpecification") || has("physicalParameters"):
		return "factsheet", nil
	case has("zoneSet"):
		return "zoneSet", nil
	case has("responses"):
		return "responses", nil
	case has("actions") || has("instantActions"):
		return "instantActions", nil
	case has("operatingMode") || has("actionStates") || has("nodeStates") || has("batteryState") || has("powerSupply"):
		return "state", nil
	case has("agvPosition") || has("velocity") || has("mobileRobotPosition") || has("plannedPath"):
		return "visualization", nil
	}
	return "", fmt.Errorf("cannot tell the topic from the message; pass --topic")
}
