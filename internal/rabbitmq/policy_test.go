/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package rabbitmq

import (
	"encoding/json"
	"regexp"
	"testing"

	rabbitmqv1 "github.com/openstack-k8s-operators/infra-operator/apis/rabbitmq/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func testRabbitMq() *rabbitmqv1.RabbitMq {
	return &rabbitmqv1.RabbitMq{
		ObjectMeta: metav1.ObjectMeta{Name: "rabbitmq", Namespace: "test-ns"},
		Spec: rabbitmqv1.RabbitMqSpec{
			RabbitMqSpecCore: rabbitmqv1.RabbitMqSpecCore{
				QueueType: ptr.To(rabbitmqv1.QueueTypeQuorumStreams),
			},
		},
	}
}

func TestStreamFanoutPolicy(t *testing.T) {
	policy, err := StreamFanoutPolicy(testRabbitMq())
	if err != nil {
		t.Fatalf("StreamFanoutPolicy returned error: %v", err)
	}

	if policy.Name != "rabbitmq"+StreamFanoutPolicySuffix {
		t.Errorf("policy name = %q, want %q", policy.Name, "rabbitmq"+StreamFanoutPolicySuffix)
	}
	if policy.Namespace != "test-ns" {
		t.Errorf("policy namespace = %q, want test-ns", policy.Namespace)
	}
	if policy.Spec.RabbitmqClusterName != "rabbitmq" {
		t.Errorf("cluster name = %q, want rabbitmq", policy.Spec.RabbitmqClusterName)
	}
	if policy.Spec.Name != "stream-fanout" {
		t.Errorf("broker policy name = %q, want stream-fanout", policy.Spec.Name)
	}
	if policy.Spec.ApplyTo != "streams" {
		t.Errorf("applyTo = %q, want streams", policy.Spec.ApplyTo)
	}
	if !regexp.MustCompile(policy.Spec.Pattern).MatchString("neutron_fanout") {
		t.Errorf("pattern %q should match stream queue neutron_fanout", policy.Spec.Pattern)
	}
	if regexp.MustCompile(policy.Spec.Pattern).MatchString("neutron_fanout_abc123") {
		t.Errorf("pattern %q must not match legacy per-subscriber queue", policy.Spec.Pattern)
	}

	var definition map[string]interface{}
	if err := json.Unmarshal(policy.Spec.Definition.Raw, &definition); err != nil {
		t.Fatalf("failed to unmarshal definition: %v", err)
	}
	if got := definition["max-length-bytes"]; got != float64(DefaultStreamMaxLengthBytes) {
		t.Errorf("max-length-bytes = %v, want %d", got, DefaultStreamMaxLengthBytes)
	}
	if got := definition["stream-max-segment-size-bytes"]; got != float64(DefaultStreamMaxSegmentSizeBytes) {
		t.Errorf("stream-max-segment-size-bytes = %v, want %d", got, DefaultStreamMaxSegmentSizeBytes)
	}
}

func TestFanoutQueueCleanupPolicy(t *testing.T) {
	policy, err := FanoutQueueCleanupPolicy(testRabbitMq())
	if err != nil {
		t.Fatalf("FanoutQueueCleanupPolicy returned error: %v", err)
	}

	if policy.Name != "rabbitmq"+FanoutQueueCleanupPolicySuffix {
		t.Errorf("policy name = %q, want %q", policy.Name, "rabbitmq"+FanoutQueueCleanupPolicySuffix)
	}
	if policy.Spec.Name != "fanout-queue-cleanup" {
		t.Errorf("broker policy name = %q, want fanout-queue-cleanup", policy.Spec.Name)
	}
	if policy.Spec.ApplyTo != "queues" {
		t.Errorf("applyTo = %q, want queues", policy.Spec.ApplyTo)
	}

	pattern := regexp.MustCompile(policy.Spec.Pattern)
	if !pattern.MatchString("neutron_fanout_abc123") {
		t.Errorf("pattern %q should match legacy queue neutron_fanout_abc123", policy.Spec.Pattern)
	}
	if pattern.MatchString("neutron_fanout") {
		t.Errorf("pattern %q must not match stream queue neutron_fanout", policy.Spec.Pattern)
	}

	var definition map[string]interface{}
	if err := json.Unmarshal(policy.Spec.Definition.Raw, &definition); err != nil {
		t.Fatalf("failed to unmarshal definition: %v", err)
	}
	if got := definition["expires"]; got != float64(DefaultFanoutQueueExpiresMs) {
		t.Errorf("expires = %v, want %d", got, DefaultFanoutQueueExpiresMs)
	}
}
