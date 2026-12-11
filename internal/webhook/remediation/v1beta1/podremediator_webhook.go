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

package v1beta1

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	remediationv1beta1 "github.com/openstack-k8s-operators/infra-operator/apis/remediation/v1beta1"
)

// nolint:unused
var podremediatorlog = logf.Log.WithName("podremediator-resource")

// SetupPodRemediatorWebhookWithManager registers the webhook for PodRemediator in the manager.
func SetupPodRemediatorWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr).For(&remediationv1beta1.PodRemediator{}).
		WithValidator(&PodRemediatorCustomValidator{}).
		WithDefaulter(&PodRemediatorCustomDefaulter{}).
		Complete()
}

// +kubebuilder:webhook:path=/mutate-remediation-openstack-org-v1beta1-podremediator,mutating=true,failurePolicy=fail,sideEffects=None,groups=remediation.openstack.org,resources=podremediators,verbs=create;update,versions=v1beta1,name=mpodremediator-v1beta1.kb.io,admissionReviewVersions=v1

// PodRemediatorCustomDefaulter handles defaulting for PodRemediator.
type PodRemediatorCustomDefaulter struct{}

var _ webhook.CustomDefaulter = &PodRemediatorCustomDefaulter{}

// Default implements webhook.CustomDefaulter.
func (d *PodRemediatorCustomDefaulter) Default(_ context.Context, obj runtime.Object) error {
	podRemediator, ok := obj.(*remediationv1beta1.PodRemediator)
	if !ok {
		return fmt.Errorf("expected a PodRemediator object but got %T", obj)
	}
	podremediatorlog.Info("Defaulting for PodRemediator", "name", podRemediator.GetName())
	podRemediator.Default()
	return nil
}

// +kubebuilder:webhook:path=/validate-remediation-openstack-org-v1beta1-podremediator,mutating=false,failurePolicy=fail,sideEffects=None,groups=remediation.openstack.org,resources=podremediators,verbs=create;update,versions=v1beta1,name=vpodremediator-v1beta1.kb.io,admissionReviewVersions=v1

// PodRemediatorCustomValidator handles validation for PodRemediator.
type PodRemediatorCustomValidator struct{}

var _ webhook.CustomValidator = &PodRemediatorCustomValidator{}

// ValidateCreate implements webhook.CustomValidator.
func (v *PodRemediatorCustomValidator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	podRemediator, ok := obj.(*remediationv1beta1.PodRemediator)
	if !ok {
		return nil, fmt.Errorf("expected a PodRemediator object but got %T", obj)
	}
	podremediatorlog.Info("Validation for PodRemediator upon creation", "name", podRemediator.GetName())
	return podRemediator.ValidateCreate()
}

// ValidateUpdate implements webhook.CustomValidator.
func (v *PodRemediatorCustomValidator) ValidateUpdate(_ context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	podRemediator, ok := newObj.(*remediationv1beta1.PodRemediator)
	if !ok {
		return nil, fmt.Errorf("expected a PodRemediator object for the newObj but got %T", newObj)
	}
	podremediatorlog.Info("Validation for PodRemediator upon update", "name", podRemediator.GetName())
	return podRemediator.ValidateUpdate(oldObj)
}

// ValidateDelete implements webhook.CustomValidator.
func (v *PodRemediatorCustomValidator) ValidateDelete(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	podRemediator, ok := obj.(*remediationv1beta1.PodRemediator)
	if !ok {
		return nil, fmt.Errorf("expected a PodRemediator object but got %T", obj)
	}
	podremediatorlog.Info("Validation for PodRemediator upon deletion", "name", podRemediator.GetName())
	return podRemediator.ValidateDelete()
}
