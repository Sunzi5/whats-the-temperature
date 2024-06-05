#include <Arduino.h>
#include <GY21.h>
#include <MQ135.h>

#define PIN_MQ135 A0

GY21 sensor;
MQ135 mq135_sensor(PIN_MQ135);

void setup()
{
    Serial.begin(115200);
    Wire.begin();
}

void loop()
{
    float temperature = sensor.GY21_Temperature();
    float humidity = sensor.GY21_Humidity();
    if (humidity > 97) {
        humidity = 97;
    }

    Serial.print("Temperature: ");
    Serial.print(temperature);
    Serial.println(" C");
    Serial.print("Humidity: ");
    Serial.print(humidity);
    Serial.println(" %");

    float correctedPPM = mq135_sensor.getCorrectedPPM(temperature, humidity);
    Serial.print("PPM: ");
    Serial.print(correctedPPM);
    Serial.println("ppm");

    Serial.println();

    delay(2000);
}
