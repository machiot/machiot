# ADR 0001: Transport-agnostic protocol; v1 targets natively networked boards

- **Status:** Accepted
- **Date:** 2026-11-08

## Context

Target boards differ in connectivity. ESP32 and ESP8266/NodeMCU have WiFi built in, but most Arduino boards (Uno, Mega) and many STM32 boards have no networking at all.

## Decision

The protocol defines envelopes and semantics independently of how they are carried, so a gateway (serial, RS485, CAN bridge) can later be added as one more transport. v1 ships only natively networked boards: ESP32, ESP8266/NodeMCU, networked Arduino (Uno R4 WiFi, Nano 33 IoT, MKR WiFi 1010) and STM32 with Ethernet.

## Consequences

- v1 scope stays small; no gateway hardware or firmware to build yet.
- Classic Arduino Uno/Mega users must wait for v2 or use a networked variant.
- Every transport must preserve the same semantics, which constrains transport design.

## Alternatives considered

- **Add-on network hardware only** (Ethernet shields, ESP-01 modems): no path for boards without spare pins.
- **Gateway only:** forces extra hardware even for boards that could connect directly.
