// vin.go: reads just the VIN (09 02) for callers that want only that: the phone identifies the car from it
// before the recorder starts. The decoding itself (multi-frame reply, check digit, model year) is in carcheck.go.
package carcheck

import "time"

// ReadVIN sends the start-up commands, wakes the protocol search and asks for the VIN. vin is empty when the car
// did not answer (ignition off, or a car without mode 09 02). checkOK is the check digit test (North American
// cars carry one; others may fail it without being wrong), year is the model year from the 10th character.
func ReadVIN(send func(string, time.Duration) string, init []string) (vin string, checkOK bool, year int) {
	for _, c := range init {
		t := 6 * time.Second
		if c == "ATZ" {
			t = 10 * time.Second
		}
		send(c, t)
	}
	send("0100", 10*time.Second)
	vin = decodeVIN(send("0902", 8*time.Second))
	if len(vin) != 17 {
		return "", false, 0
	}
	return vin, vinCheckOK(vin), vinYear(vin[9])
}
