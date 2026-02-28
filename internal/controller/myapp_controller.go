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

package controller

import (
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	appsv1alpha1 "github.com/riteshrai/myapp-operator/api/v1alpha1"
)

// MyAppReconciler reconciles a MyApp object
type MyAppReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=apps.myapp.io,resources=myapps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps.myapp.io,resources=myapps/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps.myapp.io,resources=myapps/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update;patch;delete

func (r *MyAppReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// Fetch the MyApp instance
	myapp := &appsv1alpha1.MyApp{}
	if err := r.Get(ctx, req.NamespacedName, myapp); err != nil {
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Reconcile ConfigMap
	if err := r.reconcileConfigMap(ctx, myapp); err != nil {
		log.Error(err, "Failed to reconcile ConfigMap")
		return ctrl.Result{}, err
	}

	// Reconcile Deployment
	if err := r.reconcileDeployment(ctx, myapp); err != nil {
		log.Error(err, "Failed to reconcile Deployment")
		return ctrl.Result{}, err
	}

	// Reconcile Service
	if err := r.reconcileService(ctx, myapp); err != nil {
		log.Error(err, "Failed to reconcile Service")
		return ctrl.Result{}, err
	}

	// Update status
	if err := r.updateStatus(ctx, myapp); err != nil {
		log.Error(err, "Failed to update status")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

func (r *MyAppReconciler) reconcileConfigMap(ctx context.Context, myapp *appsv1alpha1.MyApp) error {
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      myapp.Name + "-config",
			Namespace: myapp.Namespace,
		},
	}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, cm, func() error {
		data := map[string]string{
			"NATS_HOST":  myapp.Spec.NATS.Host,
			"NATS_PORT":  fmt.Sprintf("%d", myapp.Spec.NATS.Port),
			"REDIS_HOST": myapp.Spec.Redis.Host,
			"REDIS_PORT": fmt.Sprintf("%d", myapp.Spec.Redis.Port),
		}

		// Merge structured appConfig
		if myapp.Spec.AppConfig.LogLevel != "" {
			data["LOG_LEVEL"] = myapp.Spec.AppConfig.LogLevel
		}
		if len(myapp.Spec.AppConfig.FeatureFlags) > 0 {
			data["FEATURE_FLAGS"] = strings.Join(myapp.Spec.AppConfig.FeatureFlags, ",")
		}
		for k, v := range myapp.Spec.AppConfig.Settings {
			data["APP_"+strings.ToUpper(k)] = v
		}

		// Merge free-form env vars (these take highest precedence)
		for k, v := range myapp.Spec.Env {
			data[k] = v
		}

		cm.Data = data
		return controllerutil.SetControllerReference(myapp, cm, r.Scheme)
	})
	return err
}

func (r *MyAppReconciler) reconcileDeployment(ctx context.Context, myapp *appsv1alpha1.MyApp) error {
	replicas := int32(1)
	if myapp.Spec.Replicas != nil {
		replicas = *myapp.Spec.Replicas
	}

	port := myapp.Spec.Port
	if port == 0 {
		port = 8080
	}

	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      myapp.Name,
			Namespace: myapp.Namespace,
		},
	}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, dep, func() error {
		labels := map[string]string{
			"app.kubernetes.io/name":       "myapp",
			"app.kubernetes.io/instance":   myapp.Name,
			"app.kubernetes.io/managed-by": "myapp-operator",
		}

		dep.Spec = appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: labels,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:            "app",
							Image:           myapp.Spec.Image,
							ImagePullPolicy: corev1.PullIfNotPresent,
							Ports: []corev1.ContainerPort{
								{
									ContainerPort: port,
									Protocol:      corev1.ProtocolTCP,
								},
							},
							EnvFrom: []corev1.EnvFromSource{
								{
									ConfigMapRef: &corev1.ConfigMapEnvSource{
										LocalObjectReference: corev1.LocalObjectReference{
											Name: myapp.Name + "-config",
										},
									},
								},
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: "/healthz",
										Port: intstr.FromInt32(port),
									},
								},
								InitialDelaySeconds: 5,
								PeriodSeconds:       10,
							},
						},
					},
				},
			},
		}
		return controllerutil.SetControllerReference(myapp, dep, r.Scheme)
	})
	return err
}

func (r *MyAppReconciler) reconcileService(ctx context.Context, myapp *appsv1alpha1.MyApp) error {
	svcType := corev1.ServiceTypeClusterIP
	if myapp.Spec.Service.Type != "" {
		svcType = corev1.ServiceType(myapp.Spec.Service.Type)
	}

	svcPort := int32(80)
	if myapp.Spec.Service.Port != 0 {
		svcPort = myapp.Spec.Service.Port
	}

	targetPort := myapp.Spec.Port
	if targetPort == 0 {
		targetPort = 8080
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      myapp.Name,
			Namespace: myapp.Namespace,
		},
	}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		labels := map[string]string{
			"app.kubernetes.io/name":       "myapp",
			"app.kubernetes.io/instance":   myapp.Name,
			"app.kubernetes.io/managed-by": "myapp-operator",
		}

		svc.Spec = corev1.ServiceSpec{
			Type:     svcType,
			Selector: labels,
			Ports: []corev1.ServicePort{
				{
					Port:       svcPort,
					TargetPort: intstr.FromInt32(targetPort),
					Protocol:   corev1.ProtocolTCP,
				},
			},
		}
		return controllerutil.SetControllerReference(myapp, svc, r.Scheme)
	})
	return err
}

func (r *MyAppReconciler) updateStatus(ctx context.Context, myapp *appsv1alpha1.MyApp) error {
	dep := &appsv1.Deployment{}
	if err := r.Get(ctx, client.ObjectKeyFromObject(myapp), dep); err != nil {
		return err
	}

	// Re-fetch to avoid conflict with resource version changes from child resource reconciliation
	latest := &appsv1alpha1.MyApp{}
	if err := r.Get(ctx, client.ObjectKeyFromObject(myapp), latest); err != nil {
		return err
	}

	latest.Status.AvailableReplicas = dep.Status.AvailableReplicas

	condition := metav1.Condition{
		Type:               "Available",
		ObservedGeneration: latest.Generation,
	}
	if dep.Status.AvailableReplicas > 0 {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "DeploymentAvailable"
		condition.Message = fmt.Sprintf("%d replica(s) available", dep.Status.AvailableReplicas)
	} else {
		condition.Status = metav1.ConditionFalse
		condition.Reason = "DeploymentUnavailable"
		condition.Message = "No replicas available yet"
	}
	meta.SetStatusCondition(&latest.Status.Conditions, condition)

	return r.Status().Update(ctx, latest)
}

// SetupWithManager sets up the controller with the Manager.
func (r *MyAppReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&appsv1alpha1.MyApp{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.ConfigMap{}).
		Owns(&corev1.Service{}).
		Named("myapp").
		Complete(r)
}
