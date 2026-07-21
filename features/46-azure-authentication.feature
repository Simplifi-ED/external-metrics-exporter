@phase-3
Feature: Azure access security
  As a security owner
  I want read-only cloud access
  So that the observer cannot modify infrastructure

  Scenario: Authenticate with Workload Identity
    Given the observer runs in Kubernetes
    And Workload Identity is configured
    When an Azure token is requested
    Then no client secret must be required

  Scenario: Operate with read-only permissions
    Given the observer has Azure permissions
    When discovery and metric collection run
    Then no Azure write operation may be performed

  Scenario: Handle insufficient permissions
    Given one resource cannot be read
    When discovery runs
    Then the access failure must be recorded
    And other resources must continue to be processed

  Scenario: Distinguish inaccessible from deleted
    Given a previously known resource becomes inaccessible
    When discovery runs
    Then the resource must not be marked deleted solely because of authorization failure
