@phase-2
Feature: DNS dependency observation
  As a platform observer
  I want to observe DNS queries from workloads
  So that external endpoints can be mapped to consumers

  Scenario: Observe a DNS query
    Given a Pod owned by workload "api-workload" resolves "service.example.com"
    When the DNS event is processed
    Then an endpoint entity must be created
    And a DNS evidence record must be created
    And the evidence type must be "dns-observed"

  Scenario: Correlate DNS query with connection
    Given a workload resolves "service.example.com" to "10.0.10.12"
    And the workload connects to "10.0.10.12"
    When DNS and network events are correlated
    Then the endpoint must be associated with the IP
    And both DNS and network evidence must be attached

  Scenario: Handle multiple IPs
    Given a hostname resolves to multiple IP addresses
    When DNS observation runs
    Then all observed IP addresses must be associated with the endpoint

  Scenario: Handle DNS changes
    Given a hostname previously resolved to one IP
    And now resolves to another IP
    When DNS reconciliation runs
    Then the new IP must become active
    And the previous IP association must be retained historically

  Scenario: Expire stale DNS evidence
    Given a DNS relationship has not been observed beyond its retention period
    When evidence expiration runs
    Then the evidence must be marked inactive
