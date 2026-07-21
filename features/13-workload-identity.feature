@phase-4
Feature: Workload Identity correlation
  As a platform observer
  I want to resolve Kubernetes identities to cloud identities
  So that authorized resources can be identified

  Scenario: Resolve a ServiceAccount to a Managed Identity
    Given a workload uses ServiceAccount "workload-identity"
    And the ServiceAccount is configured for Azure Workload Identity
    And a federated identity credential targets a Managed Identity
    When identity discovery runs
    Then the workload must be associated with the Managed Identity

  Scenario: Resolve a Managed Identity role assignment
    Given a Managed Identity has a role assignment on a Storage Account
    When RBAC discovery runs
    Then the Storage Account must be registered as an authorization candidate
    And the evidence type must be "authorized"

  Scenario: Resolve inherited role assignments
    Given a Managed Identity has access at subscription scope
    When RBAC discovery runs
    Then supported resources in that subscription may be authorization candidates
    But none must be classified as confirmed without additional evidence

  Scenario: Preserve least privilege information
    Given a role assignment grants read access only
    When the role assignment is recorded
    Then the assigned role name and scope must be preserved

  Scenario: Handle unresolved identities
    Given a ServiceAccount contains incomplete Workload Identity annotations
    When identity discovery runs
    Then the identity relationship must be marked unresolved
    And the discovery cycle must continue
