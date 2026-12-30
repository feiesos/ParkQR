// China map coordinate helpers.
//
// expo-location / browser geolocation return WGS-84 (the GPS datum). Chinese
// map providers such as Amap display GCJ-02, so feeding raw WGS-84 coordinates
// into an Amap URL puts the marker hundreds of metres (sometimes over a
// kilometre) west/south of the real place. Convert first, then build the URL.

const PI = Math.PI;
const A = 6378245.0;
const EE = 0.00669342162296594323;

/** GCJ-02 is only defined inside mainland China's rough bounding box. */
function outOfChina(latitude: number, longitude: number): boolean {
  return (
    longitude < 72.004 ||
    longitude > 137.8347 ||
    latitude < 0.8293 ||
    latitude > 55.8271
  );
}

function transformLat(x: number, y: number): number {
  let ret =
    -100.0 +
    2.0 * x +
    3.0 * y +
    0.2 * y * y +
    0.1 * x * y +
    0.2 * Math.sqrt(Math.abs(x));
  ret +=
    ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) /
    3.0;
  ret +=
    ((20.0 * Math.sin(y * PI) + 40.0 * Math.sin((y / 3.0) * PI)) * 2.0) / 3.0;
  ret +=
    ((160.0 * Math.sin((y / 12.0) * PI) +
      320.0 * Math.sin((y * PI) / 30.0)) *
      2.0) /
    3.0;
  return ret;
}

function transformLng(x: number, y: number): number {
  let ret =
    300.0 +
    x +
    2.0 * y +
    0.1 * x * x +
    0.1 * x * y +
    0.1 * Math.sqrt(Math.abs(x));
  ret +=
    ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) /
    3.0;
  ret +=
    ((20.0 * Math.sin(x * PI) + 40.0 * Math.sin((x / 3.0) * PI)) * 2.0) / 3.0;
  ret +=
    ((150.0 * Math.sin((x / 12.0) * PI) +
      300.0 * Math.sin((x / 30.0) * PI)) *
      2.0) /
    3.0;
  return ret;
}

export type LatLng = { latitude: number; longitude: number };

/** Converts a WGS-84 GPS fix to GCJ-02 (Amap / Tencent / Apple Maps in China). */
export function wgs84ToGcj02(latitude: number, longitude: number): LatLng {
  if (outOfChina(latitude, longitude)) {
    return { latitude, longitude };
  }

  let dLat = transformLat(longitude - 105.0, latitude - 35.0);
  let dLng = transformLng(longitude - 105.0, latitude - 35.0);

  const radLat = (latitude / 180.0) * PI;
  let magic = Math.sin(radLat);
  magic = 1 - EE * magic * magic;
  const sqrtMagic = Math.sqrt(magic);

  dLat = (dLat * 180.0) / (((A * (1 - EE)) / (magic * sqrtMagic)) * PI);
  dLng = (dLng * 180.0) / ((A / sqrtMagic) * Math.cos(radLat) * PI);

  return { latitude: latitude + dLat, longitude: longitude + dLng };
}

/**
 * Formats map-ready GCJ-02 and raw WGS-84 coordinates for display.
 * Coordinates are stored as WGS-84; the GCJ-02 line is what Amap/Baidu
 * users see when they compare with a domestic map.
 */
export function coordinateLines(
  latitude: number,
  longitude: number,
  accuracy?: number | null,
): [string, string] {
  const gcj = wgs84ToGcj02(latitude, longitude);
  const precision =
    accuracy == null
      ? ""
      : ` · 精度约 ${Math.round(accuracy)} 米${accuracy > 60 ? "（偏低）" : ""}`;
  return [
    `高德坐标（GCJ-02）${gcj.latitude.toFixed(5)}, ${gcj.longitude.toFixed(5)}${precision}`,
    `GPS 原始坐标（WGS84）${latitude.toFixed(5)}, ${longitude.toFixed(5)}`,
  ];
}

/**
 * Amap marker URL for a WGS-84 coordinate.
 *
 * Amap's URI API defaults to GCJ-02. We convert explicitly instead of relying
 * on `coordinate=wgs84` so the same URL works in the web page and when Amap's
 * native app handles `callnative=1`.
 */
export function amapMarkerUrl(
  latitude: number,
  longitude: number,
  name = "ParkQR位置",
): string {
  const gcj = wgs84ToGcj02(latitude, longitude);
  const position = `${gcj.longitude.toFixed(6)},${gcj.latitude.toFixed(6)}`;
  return (
    `https://uri.amap.com/marker?position=${position}` +
    `&name=${encodeURIComponent(name)}&src=parkqr&coordinate=gaode&callnative=1`
  );
}
