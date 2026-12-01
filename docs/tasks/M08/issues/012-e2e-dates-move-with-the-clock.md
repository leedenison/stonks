---
title: E2E dates move with the clock
type: task
---

## Motivation

The requests the service makes depend on the day it runs. Price demand runs to the day
before today, and a recorded answer ends on the day of its recording. On a later day the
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

* One offset drives every date: today less the anchor day. The anchor day is the day on
  which the price answers were recorded. The configuration of `vcrproxy` states it.
* The clock of the service stays real.
* `vcrproxy` adds the offset to each configured date in a response it replays. The
  configuration names each date by route and place. A place is a JSON path in the body,
  or a header. The configuration also states the format: an ISO date, an RFC 3339
  instant, epoch seconds, epoch milliseconds or an HTTP date.
* `vcrproxy` subtracts the offset from each configured date in a request, then matches
  the request. It tries the request as sent first, because a date the service holds as a
  constant stays fixed.
* The rewrite happens on replay. A cassette holds what the provider was asked and what it
  sent.
* A recording is made at an offset of zero. Recording prices on a later day records every
  price answer again and moves the anchor day.
* `vcrproxy` serves the offset, and the e2e helpers read it there.
* A spec writes each date as it is on the anchor day. It passes the date through a
  helper, and the helper adds the offset. The rule covers fixtures, seeded rows and
  assertions. Loading a statement fixture shifts its dates.
* A spec never asserts a count of days that runs to today.
* Redaction and date rewriting may share one configuration and one way to name a JSON
  member. Planning decides whether they do. Redaction stays at record time.
* The `e2e-testing` skill gains a section on dates. The user agrees its wording first.
* An ADR records the decision.

## Tests

* Unit tests of `vcrproxy` shift a date of each format, match a request whose date moved,
  and match a request whose date is a constant.
* Planning settles how the suite is shown to pass on a later day.
