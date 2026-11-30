#pragma once
// The only include point for the ESP8266 core and vendor libraries (see esp32_vendor.h).
#pragma GCC diagnostic push
#pragma GCC diagnostic ignored "-Wconversion"
#pragma GCC diagnostic ignored "-Wshadow"
#pragma GCC diagnostic ignored "-Wunused-parameter"
#pragma GCC diagnostic ignored "-Wsign-compare"
#include <Arduino.h>
#include <EEPROM.h>
#include <Updater.h>
#include <bearssl/bearssl.h>
#include <ESP8266HTTPClient.h>
#include <ESP8266WiFi.h>
#include <MQTT.h>
#include <WiFiClientSecureBearSSL.h>
#include <WiFiManager.h>
#include <Wire.h>
#include <WebSocketsClient.h>
#include <time.h>
#include <eboot_command.h>
extern "C" {
#include <user_interface.h>
}
#pragma GCC diagnostic pop
