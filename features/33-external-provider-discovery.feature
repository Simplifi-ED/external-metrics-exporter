@phase-8
Feature: External provider discovery
  As a service owner
  I want third-party services discovered
  So that external SaaS dependencies are visible

  Scenario: Discover a generic HTTPS provider
    Given a workload connects to "api.vendor.example"
    When runtime discovery runs
    Then an external endpoint must be created
    And the provider type must initially be "generic-https"

  Scenario: Match a known provider
    Given an endpoint matches a known provider domain
    When provider matching runs
    Then the provider identity must be assigned
    And a provider adapter must be selected when available

  Scenario: Preserve unknown providers
    Given an endpoint does not match a known provider
    When provider matching runs
    Then the endpoint must remain visible
    And its provider type must remain generic

  Scenario: Merge equivalent provider endpoints
    Given multiple hostnames belong to the same provider account
    When provider reconciliation runs
    Then they may be grouped under one provider entity
    And endpoint-level relationships must remain available
