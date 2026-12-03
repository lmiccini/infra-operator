/*
Copyright 2025.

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

package v1beta1

import (
	"testing"

	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/utils/ptr"
)

func TestSpecCoreDefault_MigratesOldGracePeriod(t *testing.T) {
	oldDefault := int64(604800)
	spec := RabbitMqSpecCore{
		TerminationGracePeriodSeconds: &oldDefault,
	}

	spec.Default(false)

	if spec.TerminationGracePeriodSeconds == nil {
		t.Fatal("TerminationGracePeriodSeconds should not be nil")
	}
	if *spec.TerminationGracePeriodSeconds != 60 {
		t.Errorf("TerminationGracePeriodSeconds = %d, want 60", *spec.TerminationGracePeriodSeconds)
	}
}

func TestSpecCoreDefault_PreservesCustomGracePeriod(t *testing.T) {
	custom := int64(120)
	spec := RabbitMqSpecCore{
		TerminationGracePeriodSeconds: &custom,
	}

	spec.Default(false)

	if spec.TerminationGracePeriodSeconds == nil {
		t.Fatal("TerminationGracePeriodSeconds should not be nil")
	}
	if *spec.TerminationGracePeriodSeconds != 120 {
		t.Errorf("TerminationGracePeriodSeconds = %d, want 120", *spec.TerminationGracePeriodSeconds)
	}
}

func TestSpecCoreDefault_PreservesNewDefault(t *testing.T) {
	newDefault := int64(60)
	spec := RabbitMqSpecCore{
		TerminationGracePeriodSeconds: &newDefault,
	}

	spec.Default(false)

	if spec.TerminationGracePeriodSeconds == nil {
		t.Fatal("TerminationGracePeriodSeconds should not be nil")
	}
	if *spec.TerminationGracePeriodSeconds != 60 {
		t.Errorf("TerminationGracePeriodSeconds = %d, want 60", *spec.TerminationGracePeriodSeconds)
	}
}

func TestValidateQueueType(t *testing.T) {
	tests := []struct {
		name          string
		queueType     QueueType
		targetVersion *string
		wantErrs      int
	}{
		{name: "mirrored", queueType: QueueTypeMirrored, wantErrs: 0},
		{name: "quorum", queueType: QueueTypeQuorum, wantErrs: 0},
		{name: "quorum streams", queueType: QueueTypeQuorumStreams, wantErrs: 0},
		{
			name:          "mirrored on 4.x",
			queueType:     QueueTypeMirrored,
			targetVersion: ptr.To("4.2"),
			wantErrs:      1,
		},
		{
			name:          "quorum streams on 3.9",
			queueType:     QueueTypeQuorumStreams,
			targetVersion: ptr.To("3.9"),
			wantErrs:      0,
		},
		{
			name:          "quorum streams on 3.8",
			queueType:     QueueTypeQuorumStreams,
			targetVersion: ptr.To("3.8"),
			wantErrs:      1,
		},
		{name: "unknown value", queueType: QueueType("Bogus"), wantErrs: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := RabbitMqSpecCore{
				QueueType:     ptr.To(tt.queueType),
				TargetVersion: tt.targetVersion,
			}
			got := spec.ValidateQueueType(field.NewPath("spec"))
			if len(got) != tt.wantErrs {
				t.Errorf("ValidateQueueType() returned %d errors, want %d: %v",
					len(got), tt.wantErrs, got)
			}
		})
	}
}

func TestQueueTypeIsQuorumBased(t *testing.T) {
	tests := []struct {
		queueType QueueType
		want      bool
	}{
		{QueueTypeMirrored, false},
		{QueueTypeQuorum, true},
		{QueueTypeQuorumStreams, true},
		{QueueType(""), false},
	}
	for _, tt := range tests {
		if got := tt.queueType.IsQuorumBased(); got != tt.want {
			t.Errorf("%q.IsQuorumBased() = %t, want %t", tt.queueType, got, tt.want)
		}
	}
}
