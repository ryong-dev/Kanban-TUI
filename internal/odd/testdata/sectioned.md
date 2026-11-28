# Bakery ordering rework

Feature id: bakery-orders · ticket #12 · board #34

## Objective

Let customers order bread ahead.

## Tasks

### T1 · Durable carts — branch `feat/carts` (from `0000aaa`)
- [x] Carts survive a reload.
- [x] The checkout keeps its draft.
- [x] Tests: `cart.spec.ts` (new).

- Evidence: commit `2e49fbbb` (amended). Unit 10 passed.

### T2 · Pickup slots — branch `feat/slots`
- [x] Slots come from the shop calendar.
- [ ] Slots expire at closing time.

- Evidence: commit `0ed9e5a1`.

### T2b · Record the paid amount
- [x] T2b.1 Store the amount — `7ba15695`
- [x] T2b.2 Show it on the receipt.

### Notes for later

Plain prose with no checkboxes is not a task.

### T3 · Loyalty stamps — no branch
- [ ] T3.1 Count stamps per order.

## Acceptance criteria

- [ ] Ten orders placed in a day.

## Progress log

- 2026-10-01: T1 shipped, see `1111111`.
