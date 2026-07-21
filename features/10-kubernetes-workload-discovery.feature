@phase-1
Feature: Kubernetes workload discovery
  As a platform observer
  I want to discover Kubernetes workloads
  So that external dependencies can be associated with their consumers

  Background:
    Given the observer has read-only access to the Kubernetes API

  Scenario: Discover a Deployment
    Given a Deployment named "api-workload" exists in namespace "application"
    When the Kubernetes discovery cycle runs
    Then a workload entity named "api-workload" must be created
    And its kind must be "Deployment"
    And its namespace must be "application"
    And its cluster identifier must be recorded

  Scenario: Discover a StatefulSet
    Given a StatefulSet named "stateful-workload" exists
    When the Kubernetes discovery cycle runs
    Then a workload entity must be created
    And its kind must be "StatefulSet"

  Scenario: Discover a CronJob
    Given a CronJob named "scheduled-workload" exists
    When the Kubernetes discovery cycle runs
    Then a workload entity must be created
    And its kind must be "CronJob"

  Scenario: Associate pods with their owning Deployment
    Given a Pod is owned by a ReplicaSet
    And the ReplicaSet is owned by a Deployment
    When ownership resolution runs
    Then the Pod must be associated with the Deployment
    And the ReplicaSet must not be exposed as the primary workload

  Scenario: Associate pods with their owning StatefulSet
    Given a Pod is owned by a StatefulSet
    When ownership resolution runs
    Then the Pod must be associated with the StatefulSet

  Scenario: Detect a deleted workload
    Given a workload was previously discovered
    And the workload no longer exists
    When reconciliation runs
    Then the workload must be marked as inactive
    And its historical dependencies must be preserved
    And the deletion timestamp must be recorded

  Scenario: Ignore unsupported transient Kubernetes objects
    Given a Kubernetes object is not part of the supported resource list
    When discovery runs
    Then the object must not be represented as a primary workload
