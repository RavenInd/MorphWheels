// One outline for the launcher, notification area and in-app mark.
// Units are on a 512 square. Keep the inner counter even-odd.
export const outline = `
M66.4 222.9
C71.2 137 156.4 55.8 248.5 55.8
C275.1 55.8 294.9 66.1 299 96.1
C311.9 79 319.4 75.6 330.3 75.6
C369.9 75.6 438.1 159.5 447 232.5
C449 246.1 447 252.9 434.7 248.2
C425.1 244.7 412.2 240.7 394.4 242
L366.5 243.4
C337.2 245.4 326.2 228.4 332.4 195.6
L336.5 167
C339.9 144.5 319.4 143.8 314 168.4
L309.9 190.9
C306.5 210.6 297.6 220.2 287.4 219.5
C264.9 219.5 251.9 203.8 256 179.3
L266.2 146.5
C273.1 125.4 251.2 126.8 244.4 146.5
L228 201.1
C223.9 230.4 212.4 246.1 192.6 246.1
C170.8 246.1 158.5 227.7 161.2 204.5
L177.6 162.2
C184.4 139.7 161.2 140.4 153 166.3
L134.6 226.3
C128.5 250.9 117.6 262.5 96.4 262.5
C73.2 262.5 64.4 244.7 66.4 222.9Z
M64.4 282.3
C63.7 265.9 67.1 267.3 76.6 274.8
C97.8 292.5 116.9 289.1 142.8 287.7
C165.3 287 175.5 297.3 175.5 322.5
L175.5 337.5
C175.5 360.7 198 362.7 203.5 336.8
L216.4 289.8
C225.3 252.9 237.6 236.6 259.4 236.6
C282.6 236.6 288.1 257.7 292.1 286.3
L304.4 332.7
C311.2 360 328.3 353.9 333.1 333.4
L343.3 303.4
C354.2 269.3 367.8 268.6 406.7 269.3
C436 269.3 449.7 269.3 446.3 291.8
C440.1 361.4 345.3 456.2 277.1 456.2
C258 456.2 246.5 448 243.7 427.5
C232.8 443.2 221.9 450 203.5 449.3
C141.4 443.2 71.2 367.5 64.4 282.3Z
M244.4 340.2
C247.1 312.9 271 308.9 273.7 334.8
C275.8 351.8 274.4 378.4 271 394.1
C266.9 411.8 245.1 410.5 241.7 390.7
C239.6 377.7 242.4 350.5 244.4 340.2Z
`.trim()

// A directional pair of inner and outer shadows models each rounded lip.
// Deltas and blur radii are SVG user units, never CSS pixels.
const surfaces = {
  tile: [
    [5, 10, 21, '#dccaff', .20],
    [2, 3, 5, '#f8e9ff', .16],
    [0.7, 1, 1, '#ffffff', .24],
    [-4, -7, 14, '#070411', .48],
    [-1, -2, 2, '#080617', .33],
  ],
  raised: [
    [5, 15, 13, '#060311', .80, true],
    [1, 5, 5, '#090111', .73, true],
    [-5, -10, 13, '#560247', .47],
    [-1.2, -4, 4, '#400029', .30],
    [5, 10, 13, '#ffdbf7', .48],
    [1, 2, 3, '#ffe1fd', .36],
    [.35, .85, .85, '#fff5ff', .43],
  ],
  inset: [
    [-2, -4, 5, '#070211', .75, true],
    [1, 2.4, 4, '#ffb4ee', .20, true],
    [-4, -5, 6.6, '#ffd2ed', .45],
    [-1, -1.7, 1.8, '#ffe8f8', .57],
    [4, 9, 10, '#260226', .65],
    [2, 4, 4, '#10041a', .50],
    [.5, 1.3, 1.4, '#080215', .49],
  ],
}

function material(id) {
  const layers = ['SourceGraphic']
  const body = surfaces[id].map(([x, y, blur, color, opacity, outer], i) => {
    const layer = 'light' + i
    if (outer) layers.splice(layers.indexOf('SourceGraphic'), 0, layer)
    else layers.push(layer)
    return `  <feGaussianBlur in="SourceAlpha" stdDeviation="${blur}" result="blur"/>
  <feOffset in="blur" dx="${x}" dy="${y}" result="offset"/>
${outer ? '' : '  <feComposite in="SourceAlpha" in2="offset" operator="out" result="lip"/>\n'}  <feFlood flood-color="${color}" flood-opacity="${opacity}"/>
  <feComposite in2="${outer ? 'offset' : 'lip'}" operator="in" result="${layer}"/>`
  }).join('\n')
  return `<filter id="${id}" color-interpolation-filters="sRGB" x="-25%" y="-25%" width="150%" height="150%">
${body}
  <feMerge>${layers.map(l => `<feMergeNode in="${l}"/>`).join('')}</feMerge>
</filter>`
}

export function artwork(style, size=512, path=outline) {
  const tile = style === 'raised'
  const small = style === 'tray'
  const ink = `<linearGradient id="ink" gradientUnits="userSpaceOnUse" x1="74" y1="356" x2="444" y2="179">
  <stop stop-color="#a526fb"/><stop offset=".34" stop-color="#e12bd1"/><stop offset=".68" stop-color="#ff3ba9"/><stop offset="1" stop-color="#ff7694"/>
</linearGradient>`
  const plate = `<radialGradient id="plate" gradientUnits="userSpaceOnUse" cx="61" cy="24" r="616">
  <stop stop-color="#4b425c"/><stop offset=".4" stop-color="#302a3c"/><stop offset=".68" stop-color="#242130"/><stop offset="1" stop-color="#191724"/>
</radialGradient>`
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 512 512">
<title>MorphWheels</title>
<defs>
${ink}
${tile ? plate + '\n' + material('tile') + '\n' : ''}${small ? '' : material(style)}
</defs>
${tile ? '<rect x="5" y="5" width="502" height="502" rx="121" fill="url(#plate)" filter="url(#tile)"/>\n' : ''}<path fill="url(#ink)" fill-rule="evenodd" ${small ? 'transform="translate(-51.2 -51.2) scale(1.2)"' : 'filter="url(#' + style + ')"'} d="${path}"/>
</svg>\n`
}
