@phase-8
Feature: Provider adapter extensibility
  As a platform developer
  I want providers implemented through adapters
  So that support can be extended without changing core discovery logic

  Scenario: Match an endpoint
    Given an adapter supports a provider domain
    When endpoint matching runs
    Then the adapter must identify supported endpoints

  Scenario: Fetch usage
    Given an adapter supports usage collection
    When collection runs
    Then usage values must be returned in a normalized structure

  Scenario: Fetch limits
    Given an adapter supports quota discovery
    When collection runs
    Then provider limits must be returned

  Scenario: Fetch provider health
    Given an adapter supports health information
    When collection runs
    Then provider health must be returned

  Scenario: Declare unsupported capabilities
    Given an adapter cannot retrieve quota data
    When capabilities are queried
    Then quota support must be reported as unavailable
