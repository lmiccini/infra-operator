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

	rabbitmqv1 "github.com/openstack-k8s-operators/infra-operator/apis/rabbitmq/v1beta1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// StreamFanoutPolicySuffix is appended to the RabbitMq name to form the
	// name of the policy resource that bounds fanout stream queues.
	StreamFanoutPolicySuffix = "-stream-fanout"
	// FanoutQueueCleanupPolicySuffix is appended to the RabbitMq name to form
	// the name of the policy resource that expires legacy per-subscriber
	// fanout queues left behind by the pre-stream fanout implementation.
	FanoutQueueCleanupPolicySuffix = "-fanout-queue-cleanup"

	// streamFanoutPolicyName is the policy name applied on the broker.
	streamFanoutPolicyName = "stream-fanout"
	// fanoutQueueCleanupPolicyName is the policy name applied on the broker.
	fanoutQueueCleanupPolicyName = "fanout-queue-cleanup"

	// DefaultStreamMaxLengthBytes is the total number of bytes retained per
	// fanout stream (~15 MB). It is a starting point from the OpenStack
	// large-scale guide; size it for the expected fanout rate and the longest
	// acceptable consumer lag.
	DefaultStreamMaxLengthBytes = 15000000
	// DefaultStreamMaxSegmentSizeBytes is the maximum segment size for fanout
	// streams. Retention is applied per segment, so it must stay well below
	// DefaultStreamMaxLengthBytes.
	DefaultStreamMaxSegmentSizeBytes = 5000000
	// DefaultFanoutQueueExpiresMs is how long a legacy fanout queue may remain
	// without a consumer (one hour) before RabbitMQ deletes it.
	DefaultFanoutQueueExpiresMs = 3600000

	// streamFanoutPattern matches the stream queue name {topic}_fanout. It does
	// not match legacy per-subscriber queues named {topic}_fanout_{unique},
	// which must not receive stream-only policy definitions.
	streamFanoutPattern = `.*_fanout$`
	// legacyFanoutQueuePattern matches the per-subscriber queue names created
	// by oslo.messaging when stream fanout is disabled.
	legacyFanoutQueuePattern = `.*_fanout_.*`
)

// StreamFanoutPolicy returns the policy that bounds fanout stream queues when
// the cluster uses QueueType QuorumStreams. The policy must match only stream
// queues: applying the stream definition to quorum queues is not meaningful.
func StreamFanoutPolicy(instance *rabbitmqv1.RabbitMq) (*rabbitmqv1.RabbitMQPolicy, error) {
	return newQueuePolicy(
		instance,
		StreamFanoutPolicySuffix,
		streamFanoutPolicyName,
		streamFanoutPattern,
		"streams",
		map[string]interface{}{
			"max-length-bytes":              DefaultStreamMaxLengthBytes,
			"stream-max-segment-size-bytes": DefaultStreamMaxSegmentSizeBytes,
		},
	)
}

// FanoutQueueCleanupPolicy returns the policy that expires legacy
// per-subscriber fanout queues. The queues are deleted only after they have
// had no consumer for DefaultFanoutQueueExpiresMs, so queues still used by
// clients that have not switched to stream fanout are not affected.
func FanoutQueueCleanupPolicy(instance *rabbitmqv1.RabbitMq) (*rabbitmqv1.RabbitMQPolicy, error) {
	return newQueuePolicy(
		instance,
		FanoutQueueCleanupPolicySuffix,
		fanoutQueueCleanupPolicyName,
		legacyFanoutQueuePattern,
		// The legacy per-subscriber queues may be classic or quorum depending
		// on the queue type they were created under, so target all queue types.
		// The pattern excludes stream queues, which have no trailing suffix.
		"queues",
		map[string]interface{}{
			"expires": DefaultFanoutQueueExpiresMs,
		},
	)
}

// newQueuePolicy builds a RabbitMQPolicy resource owned by the RabbitMq
// instance for the queue pattern and definition.
func newQueuePolicy(
	instance *rabbitmqv1.RabbitMq,
	suffix string,
	brokerPolicyName string,
	pattern string,
	applyTo string,
	definition map[string]interface{},
) (*rabbitmqv1.RabbitMQPolicy, error) {
	rawDefinition, err := json.Marshal(definition)
	if err != nil {
		return nil, err
	}

	return &rabbitmqv1.RabbitMQPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      instance.Name + suffix,
			Namespace: instance.Namespace,
		},
		Spec: rabbitmqv1.RabbitMQPolicySpec{
			RabbitmqClusterName: instance.Name,
			Name:                brokerPolicyName,
			Pattern:             pattern,
			Definition:          apiextensionsv1.JSON{Raw: rawDefinition},
			Priority:            0,
			ApplyTo:             applyTo,
		},
	}, nil
}
