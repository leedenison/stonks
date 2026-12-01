---
title: E2E dates move with the clock
type: task
---

## Motivation

The requests the service makes depend on the day it runs. Price demand runs to the day
before today, and a recorded answer ends at the last bar the provider held when it was
recorded. On a later day the
replayed answer leaves days uncovered. The service then asks the next datasource, and the
recording lacks that request.

The e2e suite tests that the service behaves correctly, given the answers it expects from
a provider. The cassette tests of each client test that those expectations match what the
provider sends.

## Scope

The e2e suite passes on any day after the day of its recordings, without a new recording.

A date inside an option symbol is out of scope. The milestone that builds options builds
it.

## Design

See [013](../adr/013-the-e2e-proxy-moves-recorded-dates-and-a-spec-is-absolute-or-relative.md).

### Specs

* A spec is relative when an outcome it asserts depends on how far one of its dates lies
  from today. Every other spec is absolute.
* A relative spec is named `name.relative.spec.ts`. It writes every date through a
  helper, as the date was on the anchor day, and the helper adds the days since. Its
  statement is a standard format fixture, and loading the fixture moves its dates.
* An absolute spec writes date literals and uploads its fixture as it is. Where it needs
  today, it reads the day from a timestamp the server wrote.
* ESLint fails a date literal outside the helper in a relative spec, and fails an
  absolute spec that imports the helper.
* No absolute spec states a security that a relative spec states.
* A spec never asserts a count of days that runs to today.

### `vcrproxy`

* The clock of the service stays real. The proxy moves dates by whole UTC days, and
  measures them to the day on which it started.
* A response date moves forward by the days since its own answer was recorded. The
  recording day is the `Date` header of the answer.
* A request date moves back by the days since the anchor day, in replay and in record
  mode. The hosts file states the anchor day, and the cassette holds each request as of
  that day.
* A recording appends on any day. A fresh answer moves by nothing, and the anchor day
  stays.
* The hosts file names each date by the path of its request and its place. A response
  date is a member of the JSON body, as an ISO date or as epoch milliseconds. A request
  date is a query parameter.
* Every price bar moves. Any other date moves only for a security of a relative spec,
  and the hosts file names that security on each provider path that carries one.
* The proxy serves its start day and the anchor day, and the e2e helpers read them
  there.
* Redaction keeps its own setting. It names a member at any depth and runs at record
  time.

### Documents

* The `e2e-testing` skill gains a section on dates. The user agrees its wording first.

## Tests

* Unit tests of `vcrproxy` move a date of each format and match a request whose date
  moved. They pin the recording day and the start day.
* A unit test replays every dated answer of the shipped cassettes through the shipped
  hosts file on the anchor day and on two later days. It carries the proof that the
  suite passes on a later day.
* A check runs the ESLint rules against a relative spec and an absolute spec.
