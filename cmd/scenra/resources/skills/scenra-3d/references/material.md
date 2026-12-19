<!-- Generated from the linked Kiln library (format: "material"); do not edit by hand. Run go generate ./cmd/scenra/models after updating Kiln. -->

# Material format

*.material.yaml, NSGo Game surface materials a scene object names with material: <path>.

```text
Colours are CSS colours such as '#rrggbb'; factors run 0..1. Types: s string, b bool, i integer, n number, [t] list, {name:t} mapping. ! required.
The raster renderers draw every key. Path tracing shades the rasterizer's metallic-roughness model from baseColor, texture, procedural, metallic, roughness, clearcoat, clearcoatRoughness, sheen, subsurface, transmission, ior, emissive, opacity, alpha, doubleSided, unlit, vertexColors, filter, repeat, uv (triplanar included) and the normal, orm, metallic, roughness and emissive maps; it ignores the other keys, including anisotropy, blend, toon shading, toon, outline, rim, backlight and shader.
On an object with a model or gridMap, material replaces every glTF material, textures included; add materialOverlay: true to the object to keep them and lay only the file's shading, toon, outline and rim over each.
Material: alpha:any, anisotropy:any, backlight:any, baseColor:s, blend:s, clearcoat:n, clearcoatRoughness:n, cull:s, depth:any, doubleSided:b, emissive:s, emissiveMap:any, filter:s, heightMap:any, ior:n, metallic:n, metallicMap:s, name:s, normalMap:any, opacity:n, ormMap:s, outline:any, params:any, procedural:any, repeat:b, rim:any, roughness:n, roughnessMap:s, shader:s, shading:s, sheen:any, subsurface:any, texture:s, toon:any, transmission:n, type!:material, uid:s, unlit:b, uv:any, version!:1, vertexColors:b
AlphaSettings: cutoff:n, mode:s
AnisotropySettings: rotation:n, strength:n
BacklightSettings: color:s, strength:n
DepthSettings: test:b, write:s
HeightMap: maxLayers:i, minLayers:i, scale:n, texture:s
OutlineSettings: color:s, space:s, width:n, widthMap:any, widthVertexChannel:s
OutlineWidthMap: channel:s, texture:s
ProceduralTexture: colors:[s], direction:s, kind:s, octaves:i, scale:n, seed:i, size:i
RimSettings: amount:n, tint:n
ShaderParams: color:{name:s}, float:{name:n}, texture:{name:s}, vec2:{name:[n]}, vec3:{name:[n]}, vec4:{name:[n]}
SheenSettings: color:s, roughness:n, strength:n
SubsurfaceSettings: amount:n, color:s, radius:n
TextureMap: scale:n, strength:n, texture:s
ToonFaceShadowSettings: forward:[n], node:s, right:[n], smoothness:n, texture:s
ToonSettings: bands:n, faceShadow:any, rim:n, shadowColor:s, shadowColorKeyOnly:b, smoothness:n, specular:s, specularSize:n, specularSmoothness:n, specularStrands:b, threshold:n
UVSettings: offset:[n], scale:[n], triplanar:b
Example:
type: material
version: 1
name: Glass
baseColor: '#dfe8ee'
roughness: 0.05
transmission: 0.9
ior: 1.5
```
