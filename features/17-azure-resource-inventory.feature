@phase-3
Feature: Azure resource inventory
  As a platform observer
  I want to inventory accessible Azure resources
  So that runtime endpoints can be enriched

  Background:
    Given the observer has read-only access to one or more Azure scopes

  Scenario: Discover supported resources
    Given supported Azure resources exist
    When the inventory cycle runs
    Then each resource must be registered with:
      | field           |
      | resource ID     |
      | resource type   |
      | name            |
      | subscription ID |
      | resource group  |
      | region          |
      | SKU             |
      | tags            |

  Scenario: Discover resources across subscriptions
    Given the observer has access to multiple subscriptions
    When inventory discovery runs
    Then resources from all accessible subscriptions must be discovered

  Scenario: Refresh resource metadata
    Given a resource changes region metadata, tags or SKU
    When the inventory cycle runs
    Then the current metadata must be updated
    And previous values must remain available in history

  Scenario: Detect a deleted resource
    Given a resource was previously discovered
    And it no longer exists
    When reconciliation runs
    Then the resource must be marked deleted
    And historical dependencies must be preserved

  Scenario: Continue after an inaccessible subscription
    Given one subscription is inaccessible
    And another subscription is accessible
    When discovery runs
    Then accessible resources must still be processed
    And the inaccessible scope must be reported separately
