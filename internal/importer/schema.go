package importer

// SchemaDDL 全量重建 DDL（rgeo:migrate）。
// 要点：
//   - cellkey 列一律 COLLATE "C"：保证 B-tree 字典序 = 空间序（review P0-4）；
//   - POI 体系纯 B-tree；admin 一库两制（rings jsonb 在线 PIP + geometry 离线校验）。
const SchemaDDL = `
CREATE EXTENSION IF NOT EXISTS postgis;

DROP TABLE IF EXISTS recall_entity;
DROP TABLE IF EXISTS poi;
DROP TABLE IF EXISTS aoi;
DROP TABLE IF EXISTS street;
DROP TABLE IF EXISTS addr_interp;
DROP TABLE IF EXISTS admin_cell;
DROP TABLE IF EXISTS admin;

-- 召回表：S2 四进制 cellkey 前缀索引（点=leaf 31 字符；面=covering cell；线=采样点 leaf）
CREATE TABLE recall_entity (
    cellkey   text    COLLATE "C" NOT NULL,
    entity_id bigint  NOT NULL,
    etype     smallint NOT NULL,
    PRIMARY KEY (cellkey, entity_id, etype)
);

-- 正排：POI / 门址点
CREATE TABLE poi (
    id            bigint PRIMARY KEY,
    osm_type      char(1) NOT NULL,
    osm_id        bigint NOT NULL,
    name          text,
    class         text,
    subclass      text,
    importance    real NOT NULL DEFAULT 0,
    lng           double precision NOT NULL,
    lat           double precision NOT NULL,
    address_parts jsonb,
    tags          jsonb
);
CREATE INDEX idx_poi_osm ON poi (osm_type, osm_id);

-- 正排：AOI
CREATE TABLE aoi (
    id           bigint PRIMARY KEY,
    osm_type     char(1) NOT NULL,
    osm_id       bigint NOT NULL,
    name         text,
    class        text,
    importance   real NOT NULL DEFAULT 0,
    center_lng   double precision NOT NULL,
    center_lat   double precision NOT NULL,
    geometry     jsonb
);

-- 正排：街道
CREATE TABLE street (
    id          bigint PRIMARY KEY,
    osm_type    char(1) NOT NULL,
    osm_id      bigint NOT NULL,
    name        text,
    class       text,
    importance  real NOT NULL DEFAULT 0,
    polyline    jsonb
);

-- 门牌插值段（可选模块）
CREATE TABLE addr_interp (
    id        bigint PRIMARY KEY,
    street_id bigint,
    start_num int NOT NULL,
    end_num   int NOT NULL,
    parity    char(1) NOT NULL,
    start_lng double precision NOT NULL,
    start_lat double precision NOT NULL,
    end_lng   double precision NOT NULL,
    end_lat   double precision NOT NULL
);
CREATE INDEX idx_interp_street ON addr_interp (street_id);

-- 行政区：边界真值（PostGIS，离线校验用）+ rings jsonb（在线 PIP 用）
CREATE TABLE admin (
    id          bigint PRIMARY KEY,   -- GB/T 2260 区划码
    adm_code    bigint NOT NULL,
    admin_level smallint NOT NULL,    -- 1=省 2=市 3=区县
    name        text,
    parent_code bigint,
    rings       jsonb,
    geometry    geometry(MultiPolygon, 4326)
);

-- 行政区 covering 映射（level 0..12 混合，在线祖先链精确查表）
CREATE TABLE admin_cell (
    cellkey  text   COLLATE "C" NOT NULL,
    admin_id bigint NOT NULL,
    PRIMARY KEY (cellkey, admin_id)
);
`
