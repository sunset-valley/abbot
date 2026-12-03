import { Icon } from "./Icon";

// A map card: an agent message that links a place on Google Maps shows the
// place on a small embedded map, with buttons to open it or start
// directions. The embed needs no API key.

export type MapPlace = {
  /** What the map searches for: an address, a place name or "lat,lng". */
  query: string;
  /** The link as the agent wrote it. */
  href: string;
};

const googleHost = /^(www\.)?google\.[a-z.]+$|^maps\.google\.[a-z.]+$/i;
const latLng = /@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)/;

// mapPlace reads the place a Google Maps link points at, or null when the
// link is not one (or is a short maps.app.goo.gl link, which only Google
// can resolve).
export function mapPlace(href: string): MapPlace | null {
  let u: URL;
  try {
    u = new URL(href);
  } catch {
    return null;
  }
  if (!/^https?:$/.test(u.protocol) || !googleHost.test(u.hostname))
    return null;
  const onMaps = /^maps\./i.test(u.hostname) || u.pathname.startsWith("/maps");
  if (!onMaps) return null;
  const p = u.searchParams;
  const param =
    p.get("q") ??
    p.get("query") ??
    p.get("destination") ??
    p.get("daddr") ??
    p.get("ll");
  if (param?.trim()) return { query: param.trim(), href };
  // /maps/place/<name>/@lat,lng… and /maps/search/<name>/…
  const named = u.pathname.match(/^\/maps\/(?:place|search)\/([^/]+)/);
  if (named) {
    const name = decodeURIComponent(named[1].replace(/\+/g, " ")).trim();
    if (name) return { query: name, href };
  }
  const at = u.pathname.match(latLng);
  if (at) return { query: `${at[1]},${at[2]}`, href };
  return null;
}

// mapPlaces finds the distinct places a message's Markdown links to on
// Google Maps, in order, at most `max`.
export function mapPlaces(body: string, max = 2): MapPlace[] {
  const out: MapPlace[] = [];
  const seen = new Set<string>();
  for (const m of body.matchAll(/https?:\/\/[^\s<>()[\]"'`]+/g)) {
    const href = m[0].replace(/[.,;:!?。，；：！？）]+$/, "");
    const place = mapPlace(href);
    if (!place) continue;
    const key = place.query.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(place);
    if (out.length >= max) break;
  }
  return out;
}

const enc = encodeURIComponent;

export function MapCard({ place }: { place: MapPlace }) {
  const embed = `https://maps.google.com/maps?q=${enc(place.query)}&z=15&output=embed`;
  const directions = `https://www.google.com/maps/dir/?api=1&destination=${enc(place.query)}`;
  return (
    <div className="map-card">
      <iframe
        className="map-card-frame"
        src={embed}
        title={`Map of ${place.query}`}
        loading="lazy"
        referrerPolicy="no-referrer-when-downgrade"
      />
      <div className="map-card-foot">
        <Icon name="mapPin" size={15} />
        <span className="map-card-place" title={place.query}>
          {place.query}
        </span>
        <a
          className="map-card-btn"
          href={place.href}
          target="_blank"
          rel="noreferrer noopener"
        >
          <Icon name="external" size={13} />
          Open
        </a>
        <a
          className="map-card-btn primary"
          href={directions}
          target="_blank"
          rel="noreferrer noopener"
        >
          <Icon name="navigation" size={13} />
          Directions
        </a>
      </div>
    </div>
  );
}
