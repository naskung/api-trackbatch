import json
import sys
from pathlib import Path

if len(sys.argv) != 4:
    sys.exit("usage: python3 tool/make_places.py TH.txt NAMES_DIR OUTPUT_DIR")

geonames, names, output = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3])
BANGKOK = 1


def load(name):
    return {row["id"]: row for row in json.loads((names / name).read_text(encoding="utf-8"))}


subdistricts, districts, provinces = load("sub_district.json"), load("district.json"), load("province.json")

points = {}
with open(geonames, encoding="utf-8") as lines:
    for line in lines:
        row = line.rstrip("\n").split("\t")
        if row[7] == "ADM3":
            points[int(row[12])] = [round(float(row[4]) * 1000), round(float(row[5]) * 1000)]

missing = sorted(set(subdistricts) - set(points))
if missing:
    sys.exit(f"no coordinates for {missing[:10]}")


def district_label(district, lang):
    province = provinces[district["province_id"]]["name"][lang]
    if lang == "en":
        return f"{district['name']['en']}, {province}"
    return f"{district['prefix']['th']}{district['name']['th']} {province}"


def subdistrict_label(subdistrict, district, lang):
    if district["province_id"] == BANGKOK:
        return ""
    if lang == "en":
        return f"{subdistrict['name']['en']}, "
    return f"{subdistrict['prefix']['th']}{subdistrict['name']['th']} "


for lang in ("th", "en"):
    grouped = {}
    for key in sorted(subdistricts):
        subdistrict = subdistricts[key]
        district = districts[subdistrict["district_id"]]
        group = grouped.setdefault(district["id"], [district_label(district, lang)])
        group += [subdistrict_label(subdistrict, district, lang), *points[key]]
    text = json.dumps(list(grouped.values()), ensure_ascii=False, separators=(",", ":"))
    (output / f"{lang}.json").write_text(text + "\n", encoding="utf-8")
    print(lang, len(grouped), "districts", len(subdistricts), "subdistricts", len(text.encode()), "bytes")
