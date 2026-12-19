<!-- Generated from the linked Kiln library (format: "assembly"); do not edit by hand. Run go generate ./cmd/scenra/models after updating Kiln. -->

# Assembly format

*.assembly.yaml, sculpt, CAD and model parts with procedural PBR materials combined into one model.

```text
Axes: +Y up, lengths m, angles rad. Paths are relative to this file.
Types: s string, b bool, i integer, n number, v3 [n,n,n]. ! required, =default, a|b choice. material also takes a preset name directly.
n, i take expressions of seed, earlier params, cad functions, rand(lo,hi) randint(lo,hi) jitter(x,d).
File: version!:i (1), name:s, params:{name:e}, seed:i (also sculpt parts'), palette:s (.hex file every colour must be from), materials:{name:Material} (procedural PBR materials), parts!:[Part] (in order)
Material: preset:brushed-metal|painted-metal|leather|wood|fabric|stone|brick|tiles|planks|cobblestone|metal-plate|stylized-flat|stylized-toon (or texture), texture:s (*.texture.yaml path; not with preset, color, roughness, metallic), tileSize:n=1 m (per repeat across the width, box-projected; 0 stretches over a UV atlas), strip:s (trim sheet strip to map faces onto; not with tileSize), size:i|v2=512 (texture px, N or [w,h], powers of two 64..4096), seed:i=0, scale:n (pattern scale), color,wearColor,grimeColor:s (#rrggbb), roughness:v2 ([min,max]), metallic:n (0..1), bump:n (>=0), edgeWear,creviceGrime:n (0..1)
Part: Exactly one of sculpt, cad or model. id!:s (unique), sculpt:s (*.sculpt.yaml path), cad:s (*.cad.yaml path), model:s (.glb/.gltf/.obj/.stl path), attachTo:s (bone or node of an earlier part to parent a rigid part under), pos:v3 m, rot:v3 (XYZ Euler), scale:v3=[1,1,1], material:s (materials name or preset), bakePBR:b (bake the material into textures), texSize:i (atlas px at tileSize 0, power of two 64..4096), hideMaterials:[s] (model only: material name globs to drop), conformTo:s (earlier part whose surface this one is pushed out of), conformOffset:n (>=0 clearance; needs conformTo), transferSkinFrom:s (earlier rigged part to copy skin weights from; not with attachTo), referenceOnly:b (use for conformTo/transferSkinFrom only, not exported), mergeByMaterial:b=true (cad only: one mesh per material, dropping static sub-part nodes), params:{name:n} (cad or sculpt: values for the file's params), build:Build (sculpt only: sculpt build options), shapes:[Shape] (morph targets added in the part's own space), autoRig:AutoRig (rig and skin at build time, as the built-in compiler; not with attachTo, transferSkinFrom)
Build: Sculpt build options; unset keeps its defaults. resolution:i (12..1024; default the file's), smooth:i=2 (0..50), decimate:n (ratio in (0,1); not with targetTris), targetTris:i (default the file's triangles), colorTexture:s=auto (auto|off|64..4096; one size for all maps), normalMap,aoMap,ormMap:s=auto, aoRadius:n m, aoStrength:n (0..1), pose:s (the sculpt's poses name)
Shape: preset, or name with regions. preset:visemes|arkit|vrm (procedural face shapes, approximate), name:s (morph target name), regions:[ShapeRegion] (soft regions, added where they overlap)
ShapeRegion: center!:v3 m, radius!:n m (> 0; the move fades to 0 at it), move!:v3 m
AutoRig: the built-in compiler. template:humanoid|quadruped|bird|serpent|hexapod|spider=humanoid, up:s=+y (axis the part stands along), front:s=+z (axis it faces), voxels:i=160 (48..256), orient:world|bone=world, landmarks:{name:v3} (joint positions in the part's frame; names in the built-in compiler
Example:
version: 1
name: hero
materials:
  armor: {preset: painted-metal, color: '#3b5998', edgeWear: 0.6}
parts:
  - {id: body, sculpt: body.sculpt.yaml}
  - {id: helmet, cad: helmet.cad.yaml, attachTo: head, pos: [0, 0.1, 0], material: armor}
```
