"""Reads IFC files with IfcOpenShell and compares them with the geometry.json they were written from.

    python check.py geometry.json building.ifc [geometry.json building.ifc ...]
"""

import collections
import json
import sys

import ifcopenshell
import ifcopenshell.geom
import ifcopenshell.util.element
import ifcopenshell.util.shape
import ifcopenshell.validate


def cone(a, b, c):
    """Six times the volume between a triangle and the origin."""
    return (a[0] * (b[1] * c[2] - b[2] * c[1]) - a[1] * (b[0] * c[2] - b[2] * c[0])
            + a[2] * (b[0] * c[1] - b[1] * c[0]))


def volume(solid):
    """m³ of a solid of geometry.json, by its definition and not by the way it is written."""
    low, high, total = solid["bottom"], solid["top"], 0
    for i in range(1, len(low) - 1):
        total += cone(high[0], high[i], high[i + 1]) - cone(low[0], low[i], low[i + 1])
    for i in range(len(low)):
        j = (i + 1) % len(low)
        total += cone(low[i], low[j], high[j]) + cone(low[i], high[j], high[i])
    return abs(total) / 6e9


def here(objects):
    return [x for x in objects if x["state"] in ("existing", "under_construction")]


def problems(geometry, file):
    log = ifcopenshell.validate.json_logger()
    ifcopenshell.validate.validate(file, log, express_rules=True)
    for s in log.statements:
        yield s["message"]

    settings = ifcopenshell.geom.settings()
    local = ifcopenshell.geom.settings()
    settings.set("use-world-coords", True)
    size, box, low, high = {}, {}, [1e9] * 3, [-1e9] * 3
    for product in file.by_type("IfcProduct"):
        if not product.Representation or product.is_a("IfcOpeningElement"):
            continue
        size[key(product)] = 0
        for body in product.Representation.Representations[0].Items:
            shape = ifcopenshell.geom.create_shape(local, body)
            edges = collections.Counter()
            for a, b, c in ifcopenshell.util.shape.get_faces(shape):
                edges.update([(a, b), (b, c), (c, a)])
            if any(edges[b, a] != n for (a, b), n in edges.items()):
                yield f"{key(product)}: a body is not closed"
            content = ifcopenshell.util.shape.get_volume(shape)
            if content <= 0:
                yield f"{key(product)}: a body is inside out"
            size[key(product)] += content
        if not product.is_a("IfcSpace"):
            shape = ifcopenshell.geom.create_shape(settings, product)  # the points live as long as this does
            points = ifcopenshell.util.shape.get_vertices(shape.geometry)
            box[key(product)] = [*points.min(axis=0), *points.max(axis=0)]
            low = [min(a, b) for a, b in zip(low, points.min(axis=0))]
            high = [max(a, b) for a, b in zip(high, points.max(axis=0))]
    furniture = [x["id"] for x in geometry["elements"]
                 if x["solids"] and geometry["types"][x["type"]]["ifc"] == "IfcFurniture"]  # may stand outside
    for got, wanted in zip(low + high, sum(geometry["building"]["bbox"], [])):
        if abs(got * 1000 - wanted) > 1 and not furniture:
            yield f"the building reaches to {got * 1000:.0f}, not {wanted}"

    for kind in ("walls", "slabs", "stairs"):
        for x in here(geometry[kind]):
            wanted = sum(map(volume, x["solids"]))
            if abs(size.get(x["id"], 0) - wanted) > 0.0005:
                yield f"{x['id']} has {size.get(x['id'], 0):.3f} m³, not {wanted:.3f}"
            corners = [p for s in x["solids"] for p in s["bottom"] + s["top"]]
            wanted = [f(p[i] for p in corners) for f in (min, max) for i in range(3)]
            if x["id"] in box and any(abs(a * 1000 - b) > 0.1 for a, b in zip(box[x["id"]], wanted)):
                yield f"{x['id']} is in the wrong place"
    for x in here(geometry["rooms"]):
        if abs(size.get(x["id"], 0) - x["volume"]) > max(0.06, 0.003 * x["volume"]):
            yield f"{x['id']} has {size.get(x['id'], 0):.2f} m³, not {x['volume']}"

    levels = {s.GlobalId: s.Elevation for s in file.by_type("IfcBuildingStorey")}
    if sorted(levels.values()) != sorted(s["elevation"]["value"] for s in geometry["storeys"]):
        yield f"levels {sorted(levels.values())}"
    tags = {x.Tag: x for x in file.by_type("IfcElement")}
    for x in here(geometry["openings"]):
        holes = [h for h in file.by_type("IfcOpeningElement") if h.Tag == x["id"]]
        walls = [h.VoidsElements[0].RelatingBuildingElement.Tag for h in holes]
        if sorted(walls) != sorted(x.get("walls") or [x["wall"]]):
            yield f"{x['id']} is in {walls}"
        if geometry["types"][x["type"]]["ifc"] == "IfcOpeningElement":
            continue
        filling = next(f for f in file.by_type("IfcWindow") + file.by_type("IfcDoor") if f.Tag == x["id"])
        if (filling.OverallWidth, filling.OverallHeight) != (x["width"]["value"], x["height"]["value"]):
            yield f"{x['id']} is {filling.OverallWidth} x {filling.OverallHeight}"
        if filling.FillsVoids[0].RelatingOpeningElement not in holes:
            yield f"{x['id']} fills another hole"
    for x in here(geometry["walls"]):
        common = ifcopenshell.util.element.get_psets(tags[x["id"]]).get("Pset_WallCommon", {})
        if common.get("IsExternal") != x["external"]:
            yield f"{x['id']}: outside or not?"
    guids = [x.GlobalId for x in file.by_type("IfcRoot")]
    if len(guids) != len(set(guids)):
        yield "two objects have the same identity"


def key(product):
    return product.Name if product.is_a("IfcSpace") else getattr(product, "Tag", None) or product.GlobalId


bad = 0
for source, path in zip(sys.argv[1::2], sys.argv[2::2]):
    with open(source, encoding="utf-8") as f:
        found = list(problems(json.load(f), ifcopenshell.open(path)))
    bad += len(found)
    print(f"{path}: {len(found)} problems")
    for text in found[:20]:
        print("  " + " ".join(text.split())[:300])
sys.exit(bad > 0)
