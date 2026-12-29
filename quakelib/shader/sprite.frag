// SPDX-License-Identifier: GPL-2.0-or-later
#version 330
in float FogFragCoord;
in vec2 Texcoord;
out vec4 frag_color;
uniform sampler2D tex;
uniform float alpha;
uniform float FogDensity;
uniform vec4 FogColor;

void main() {
  vec4 color = texture(tex, Texcoord);
  if (color.a < 0.666)
    discard;
  float fog = exp(-FogDensity * FogDensity * FogFragCoord * FogFragCoord);
  fog = clamp(fog, 0.0, 1.0);
  vec3 rgb = mix(FogColor.rgb, color.rgb, fog);
  frag_color = vec4(rgb, color.a * alpha);
}
