# The e2e proxy moves recorded dates, and a spec is absolute or relative

The service asks for prices up to the last completed day. See
[005](005-the-days-held-are-demanded.md). A recorded bar series ends at the last bar the
provider held when it was recorded, and coverage ends at the last bar. See
[011](011-price-coverage-ends-at-the-last-price-served.md). On a later day every held
listing therefore has uncovered days, the service asks the next datasource for them, and
the recording lacks that request.

The e2e suite tests what the service does with the answers it expects from a provider.
The cassette tests of each client test that a provider sends those answers. So the e2e
recordings need to be faithful on the day they are made, and they may be adjusted when
they are replayed.

## Decision

The clock of the service stays real. `vcrproxy` moves dates as it answers, and a
cassette keeps what the provider was asked and what it sent.

A spec is **relative** when an outcome it asserts depends on how far one of its dates
lies from today. Every date of a relative spec is then relative: the fixture, the
requests the service derives from it, the recorded answers about its securities and the
assertions. Every other spec is **absolute**, and its dates are fixed. The rule is about
the code under test. A price fetch runs from the first day held to the last completed
day, so the days it prices depend on that distance.

A spec that needs only the value of today stays absolute. It reads the day from a
timestamp the server wrote.

The proxy moves two kinds of date, each by whole UTC days:

* A response date moves forward by the days since its own answer was recorded. Every
  price bar is such a date, for every security, because an upload in an absolute spec
  starts a price fetch too.
* A request date moves back by the days since the anchor day. The cassette holds the
  request as of the anchor day, and a relative spec writes its dates as of that day.

Any date other than a bar moves only for a security of a relative spec. The proxy tells
the two kinds of spec apart by the security in the request, so an absolute spec never
states a security that a relative spec states.

## Considered options

* A clock in the service that configuration can set. The e2e stack runs the binary that
  ships, and a settable clock is a switch that only a test uses.
* Extending each recorded series to today with invented bars. The proxy would then
  compensate for a spec that fixes its dates against a moving day.
* Moving every date of every spec. The fixtures are broker exports in four formats, and
  a scenario fixed against a constant of the service, such as the first day of Massive's
  history, breaks once it moves far enough.
* A rule that names prices. Prices are the first case of the rule and will not be the
  last: the expiry of an option against today is another.

## Consequences

* For a relative spec the two offsets differ by the days from the anchor day to the day
  on which its answers were recorded. That difference never changes, so a spec that
  passes when it is recorded passes on every later day.
* A recording appends on any day, because a fresh answer moves by nothing.
* A run that crosses midnight UTC can fail a relative spec. The proxy fixes its days
  when it starts, and the service reads its clock on each request.
