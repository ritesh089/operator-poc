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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// NATSConfig defines connection info for external NATS.
type NATSConfig struct {
	// Host is the NATS service hostname.
	Host string `json:"host"`
	// Port is the NATS service port.
	// +kubebuilder:default=4222
	Port int32 `json:"port,omitempty"`
}

// RedisConfig defines connection info for external Redis.
type RedisConfig struct {
	// Host is the Redis service hostname.
	Host string `json:"host"`
	// Port is the Redis service port.
	// +kubebuilder:default=6379
	Port int32 `json:"port,omitempty"`
}

// AppConfig defines well-known application configuration settings.
type AppConfig struct {
	// LogLevel sets the application log level (e.g. debug, info, warn, error).
	// +optional
	LogLevel string `json:"logLevel,omitempty"`
	// FeatureFlags is a list of feature flags to enable.
	// +optional
	FeatureFlags []string `json:"featureFlags,omitempty"`
	// Settings is a map of typed configuration values (e.g. timeout, maxRetries).
	// +optional
	Settings map[string]string `json:"settings,omitempty"`
}

// ServiceConfig defines the K8s Service settings.
type ServiceConfig struct {
	// Type is the Kubernetes Service type (ClusterIP, NodePort, LoadBalancer).
	// +kubebuilder:default=ClusterIP
	Type string `json:"type,omitempty"`
	// Port is the Service port.
	// +kubebuilder:default=80
	Port int32 `json:"port,omitempty"`
}

// MyAppSpec defines the desired state of MyApp.
type MyAppSpec struct {
	// Image is the container image to run.
	Image string `json:"image"`
	// Replicas is the desired number of pods.
	// +kubebuilder:default=1
	Replicas *int32 `json:"replicas,omitempty"`
	// Port is the application listen port.
	// +kubebuilder:default=8080
	Port int32 `json:"port,omitempty"`
	// NATS connection configuration.
	NATS NATSConfig `json:"nats"`
	// Redis connection configuration.
	Redis RedisConfig `json:"redis"`
	// Env is a free-form map of extra environment variables injected into the app.
	// +optional
	Env map[string]string `json:"env,omitempty"`
	// AppConfig provides well-known application configuration (logLevel, featureFlags, settings).
	// +optional
	AppConfig AppConfig `json:"appConfig,omitempty"`
	// Service configuration for the K8s Service.
	// +optional
	Service ServiceConfig `json:"service,omitempty"`
}

// MyAppStatus defines the observed state of MyApp.
type MyAppStatus struct {
	// AvailableReplicas is the number of pods in ready state.
	AvailableReplicas int32 `json:"availableReplicas,omitempty"`
	// Conditions represent the latest available observations of the MyApp's state.
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Image",type=string,JSONPath=`.spec.image`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Available",type=integer,JSONPath=`.status.availableReplicas`

// MyApp is the Schema for the myapps API.
type MyApp struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MyAppSpec   `json:"spec,omitempty"`
	Status MyAppStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MyAppList contains a list of MyApp.
type MyAppList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MyApp `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MyApp{}, &MyAppList{})
}
