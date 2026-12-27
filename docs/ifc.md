# IFC export

`nosquare export ifc [directory or geometry.json]` writes the building as IFC4 (ISO 16739-1:2018, schema `IFC4`), as a text file after ISO 10303-21. The input is only the [geometry](geometry-format.md). The same input gives the same bytes.

| In the building | In the file |
|---|---|
| building, north, terrain level | `IfcBuilding`, `TrueNorth` of the context, `ElevationOfTerrain` |
| storey | `IfcBuildingStorey` with its elevation; everything in it is placed relative to it |
| room | `IfcSpace` with the air between floor and ceiling as its body; `Name` is the id, `LongName` the name; perimeter, volume, area and clear height as quantities |
| wall | `IfcWall`, layers as `IfcMaterialLayerSet`, `Pset_WallCommon` |
| opening | `IfcOpeningElement` that voids its wall, one for every wall it goes through; `IfcWindow` or `IfcDoor` fills it. A passage or niche stays empty |
| floor construction, roof | `IfcSlab`; the slopes of a roof belong to one `IfcRoof` |
| stair | `IfcStair` with number and height of the risers |
| beam, column, rafter, chimney, railing, lift | the class that the [registry](../registry/types) names for the type |

Not in the file: pipes, cables and devices, furniture, the plot, everything made from a template also when it is built in (steps with a landing, partitions, shower screens, terrace roofs), and everything planned or removed.

What a reader should know:

- **Shape.** Bodies are closed surfaces of flat faces (`IfcPolygonalFaceSet`), as in the Reference View. Walls that lean and floors that sag stay as they were measured. A program that wants walls with a profile and a height has to rebuild them.
- **Openings are cut already.** The body of a wall has its holes. The shape of an `IfcOpeningElement` is there as `Reference`, so nothing is cut twice.
- **Layers of a roof** are not in the file; the slab has their thickness.
- **Roof windows** lie on the roof, and the roof stays closed below them: the file has no opening in it.
- **Windows and doors** are a plain frame with one pane or leaf in the middle of the wall. Their size is measured, their profile is not.
- **How sure it is.** `Nosquare_Survey` has `Id`, `Provenance` (`survey`, `plan`, `assumed`, …) and `Determined`; for a storey they speak of its level. Rooms have `ClearHeightProvenance` and `ClearHeightDetermined` as well, the building the same for its terrain. A room that is not determined has a shape but no quantities, and one without a determined height no volume, so a list does not count a guess.
- **Identity.** The `GlobalId` follows from the id of the building and of the object. It stays the same in every export.
- **What is missing.** When the shape of something cannot be computed, the file is written without it. The building then has `Nosquare_Missing`, a property for each object with the reason. A room is there all the same, with its size and a remark, only without a body.
- **Time stamp.** The day of the last observation, or 1970-01-01 for a `geometry.json`, which has none.

`ifc/testdata/check.py` reads the files of all three examples with [IfcOpenShell](https://ifcopenshell.org) and compares them with the geometry: rules of the schema, closed bodies, volumes of walls, slabs, stairs and rooms, levels, sizes of openings and which wall they belong to. CI runs it in a container without network.
