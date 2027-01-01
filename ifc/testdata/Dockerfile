# A foreign reader for the files this package writes, see check.py.
FROM python:3.15-slim@sha256:0f67aa500f18586fe4e9bb124c4431661e28e5254fddab76027fc8b8fc751b8a
RUN pip install --no-cache-dir --no-deps ifcopenshell==0.8.4 numpy==2.5.5 shapely==2.2.0 lark==1.3.1 isodate==0.7.2 \
    python-dateutil==4.0.0 typing_extensions==4.16.0 pytest==9.2.0 pluggy==1.7.0 iniconfig==2.3.1 packaging==26.4 Pygments==2.21.1
USER 65534
COPY check.py /
ENTRYPOINT ["python", "-I", "/check.py"]
