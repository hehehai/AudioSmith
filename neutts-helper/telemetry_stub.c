/*
 * Zero-telemetry stub for Apple builds of audiosmith-neutts.
 * Telemetry is permanently disabled at compile time
 * (NEUTTS_TELEMETRY_DEFAULT=-1, NEUTTS_TELEMETRY_URL=""), and upstream's
 * src/telemetry_apple.m is excluded from compilation so no uploader code or
 * telemetry strings enter the binary.
 */
void nt_telemetry_platform_start(void) {}
