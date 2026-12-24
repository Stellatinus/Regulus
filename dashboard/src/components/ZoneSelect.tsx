import { useMemo } from "react";
import { Select, type SelectProps } from "./Controls";

const FALLBACK_ZONES = [
  "Europe/Rome",
  "Europe/London",
  "Europe/Berlin",
  "Europe/Paris",
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "Asia/Tokyo",
  "Asia/Singapore",
  "Australia/Sydney",
];

function zoneNames(current: string): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] };
  let zones = FALLBACK_ZONES;
  try {
    zones = intl.supportedValuesOf?.("timeZone") ?? FALLBACK_ZONES;
  } catch {
    // An older browser: the short list and the value already chosen.
  }
  // The browser's list leaves UTC out.
  return Array.from(new Set(["UTC", ...zones, ...(current ? [current] : [])]));
}

// ZoneSelect is a Select of IANA time zones (#865). The empty value is "no zone
// of my own"; defaultLabel says what is used then.
export function ZoneSelect({ value, defaultLabel, ...props }: Omit<SelectProps, "options" | "value"> & { value: string; defaultLabel: string }) {
  const options = useMemo(
    () => [{ value: "", label: defaultLabel }, ...zoneNames(value).map((z) => ({ value: z, label: z }))],
    [value, defaultLabel],
  );
  return <Select {...props} value={value} options={options} />;
}
