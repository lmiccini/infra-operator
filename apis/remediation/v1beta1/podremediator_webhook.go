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
	"fmt"
	"os"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

var podremediatorlog = logf.Log.WithName("podremediator-resource")

// Default implements webhook.Defaulter so a webhook will be registered for the type.
func (r *PodRemediator) Default() {
	podremediatorlog.Info("default", "name", r.Name)
}

// ValidateCreate validates PodRemediator creation.
func (r *PodRemediator) ValidateCreate() (admission.Warnings, error) {
	podremediatorlog.Info("validate create", "name", r.Name)
	if allErrs := r.validatePodRemediator(nil); len(allErrs) > 0 {
		return nil, apierrors.NewInvalid(GroupVersion.WithKind("PodRemediator").GroupKind(), r.Name, allErrs)
	}
	return nil, nil
}

// ValidateUpdate validates PodRemediator update.
func (r *PodRemediator) ValidateUpdate(old runtime.Object) (admission.Warnings, error) {
	podremediatorlog.Info("validate update", "name", r.Name)
	oldPR, ok := old.(*PodRemediator)
	if !ok || oldPR == nil {
		return nil, apierrors.NewInternalError(fmt.Errorf("unable to convert existing object"))
	}
	if allErrs := r.validatePodRemediator(oldPR); len(allErrs) > 0 {
		return nil, apierrors.NewInvalid(GroupVersion.WithKind("PodRemediator").GroupKind(), r.Name, allErrs)
	}
	return nil, nil
}

// ValidateDelete validates PodRemediator deletion.
func (r *PodRemediator) ValidateDelete() (admission.Warnings, error) {
	podremediatorlog.Info("validate delete", "name", r.Name)
	return nil, nil
}

func getPodRemediatorAllowedNamespaces() []string {
	env := os.Getenv("PODREMEDIATOR_ALLOWED_NAMESPACES")
	if env == "" {
		return nil
	}
	parts := strings.Split(env, ",")
	allowed := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			allowed = append(allowed, v)
		}
	}
	return allowed
}

func isNamespaceAllowed(ns string, allowed []string) bool {
	for _, a := range allowed {
		if a == ns {
			return true
		}
	}
	return false
}

func (r *PodRemediator) validatePodRemediator(_ *PodRemediator) field.ErrorList {
	var allErrs field.ErrorList

	allowed := getPodRemediatorAllowedNamespaces()

	// If no allowlist configured, only the CR's own namespace is allowed (secure default).
	// This prevents tenant-supplied cross-namespace scope when operator is not explicitly configured
	// for multi-namespace operation (CVE-2026-133354 finding 2).
	if len(allowed) == 0 {
		for idx, ns := range r.Spec.Namespaces {
			if ns != r.Namespace {
				allErrs = append(allErrs, field.Invalid(
					field.NewPath("spec").Child("namespaces").Index(idx),
					ns,
					"cross-namespace scope not allowed: spec.namespaces may only contain the CR's own namespace when PODREMEDIATOR_ALLOWED_NAMESPACES is not set; delete the field to use own namespace or configure allowlist"))
			}
		}
		return allErrs
	}

	// Allowlist configured - each entry must be in allowlist.
	for idx, ns := range r.Spec.Namespaces {
		if !isNamespaceAllowed(ns, allowed) {
			allErrs = append(allErrs, field.Invalid(
				field.NewPath("spec").Child("namespaces").Index(idx),
				ns,
				"namespace not in PODREMEDIATOR_ALLOWED_NAMESPACES allowlist"))
		}
	}

	return allErrs
}
