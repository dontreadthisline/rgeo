package commands

import (
	"fmt"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"rgeo/app/services"
	"rgeo/internal/entity"
	"rgeo/internal/geo"
	"rgeo/internal/recall"
	"rgeo/internal/storage"
)

// SelfTestCommand rgeo:selftest 三个可单测不变式（review P2#3，拦 P0-1/P0-2/P0-3）：
//  1. admin：进程内 PIP 与 PostGIS ST_Contains 全量一致；
//  2. AOI 召回完备性：AOI 内部点必召回该 AOI（拦 P0-1）；
//  3. 街道召回完备性：距街道 ≤50m 的点必召回该街道（拦 P0-3）。
type SelfTestCommand struct{}

// NewSelfTestCommand 构造。
func NewSelfTestCommand() *SelfTestCommand {
	return &SelfTestCommand{}
}

// Signature 命令签名。
func (r *SelfTestCommand) Signature() string {
	return "rgeo:selftest"
}

// Description 命令描述。
func (r *SelfTestCommand) Description() string {
	return "自检：admin PIP vs PostGIS 一致性 / AOI 召回完备性 / 街道召回完备性"
}

// Extend 命令扩展。
func (r *SelfTestCommand) Extend() command.Extend {
	return command.Extend{Category: "rgeo"}
}

// Handle 执行。
func (r *SelfTestCommand) Handle(ctx console.Context) error {
	db, err := services.DB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	fails := 0
	fails += selfTestAdmin(ctx, db)
	fails += selfTestAOI(ctx, db)
	fails += selfTestStreet(ctx, db)

	if fails > 0 {
		return fmt.Errorf("selftest 失败 %d 项", fails)
	}
	ctx.Info("selftest 全部通过")
	return nil
}

// interiorPoints 在多边形内网格采样至多 n 个点。
func interiorPoints(mp geo.MultiPolygon, n int) []geo.Pt {
	var out []geo.Pt
	for _, poly := range mp {
		if len(poly) == 0 {
			continue
		}
		ring := poly[0]
		minLng, minLat, maxLng, maxLat := geo.PolylineBounds(ring)
		for gx := 1; gx <= 6; gx++ {
			for gy := 1; gy <= 6; gy++ {
				lng := minLng + (maxLng-minLng)*float64(gx)/7
				lat := minLat + (maxLat-minLat)*float64(gy)/7
				if geo.PointInPolygonLngLat(lng, lat, poly) {
					out = append(out, geo.Pt{lng, lat})
					if len(out) >= n {
						return out
					}
				}
			}
		}
	}
	return out
}

func selfTestAdmin(ctx console.Context, db *storage.DB) int {
	ids, err := db.AllAdminIDs(ctx)
	if err != nil {
		ctx.Error("admin 加载失败: " + err.Error())
		return 1
	}
	admins, err := db.FetchAdmins(ctx, ids)
	if err != nil {
		ctx.Error("admin 加载失败: " + err.Error())
		return 1
	}
	checked, bad := 0, 0
	for _, a := range admins {
		pts := interiorPoints(a.Rings, 2)
		for _, p := range pts {
			// 进程内 PIP
			inProc := geo.PointInMulti(p[0], p[1], a.Rings)
			// PostGIS 真值
			var inPG int
			if err := db.Pool().QueryRow(ctx,
				"SELECT 1 FROM admin WHERE id=$1 AND ST_Contains(geometry, ST_SetSRID(ST_MakePoint($2,$3),4326))",
				a.Rec.ID, p[0], p[1]).Scan(&inPG); err != nil {
				if err.Error() == "no rows in result set" {
					inPG = 0
				} else {
					ctx.Error(fmt.Sprintf("admin %d ST_Contains 查询失败: %v", a.Rec.ID, err))
					bad++
					continue
				}
			}
			checked++
			if (inProc && inPG == 0) || (!inProc && inPG == 1) {
				bad++
				ctx.Error(fmt.Sprintf("admin %d PIP 不一致: in-proc=%v postgis=%v pt=(%v,%v)",
					a.Rec.ID, inProc, inPG == 1, p[0], p[1]))
			}
		}
	}
	if checked == 0 {
		ctx.Info("admin PIP 自检: 无样本（空库？跳过）")
		return 0
	}
	ctx.Info(fmt.Sprintf("admin PIP vs PostGIS: %d 样本, 不一致 %d", checked, bad))
	if bad > 0 {
		return 1
	}
	return 0
}

func selfTestAOI(ctx console.Context, db *storage.DB) int {
	ids, err := db.AllAOIIDs(ctx, sampleAOI)
	if err != nil {
		ctx.Error("aoi 加载失败: " + err.Error())
		return 1
	}
	svc := recall.New(db, recallConfig())
	checked, bad := 0, 0
	for _, id := range ids {
		aois, err := db.FetchAOIs(ctx, []int64{id})
		if err != nil || len(aois) == 0 {
			continue
		}
		a := aois[0]
		pts := interiorPoints(a.Polygons, 2)
		for _, p := range pts {
			checked++
			cands, err := svc.Recall(ctx, entity.LatLng{Lng: p[0], Lat: p[1]}, 100)
			if err != nil {
				ctx.Error("recall 失败: " + err.Error())
				bad++
				continue
			}
			found := false
			for _, c := range cands {
				if c.EType == entity.ETypeAOI && c.EntityID == id {
					found = true
				}
			}
			if !found {
				bad++
				ctx.Error(fmt.Sprintf("AOI 召回缺失: id=%d name=%s pt=(%v,%v)",
					id, a.Name, p[0], p[1]))
			}
		}
	}
	if checked == 0 {
		ctx.Info("AOI 召回自检: 无样本（空库？跳过）")
		return 0
	}
	ctx.Info(fmt.Sprintf("AOI 内部点召回完备性: %d 样本, 缺失 %d", checked, bad))
	if bad > 0 {
		return 1
	}
	return 0
}

func selfTestStreet(ctx console.Context, db *storage.DB) int {
	ids, err := db.AllStreetIDs(ctx, sampleStreet)
	if err != nil {
		ctx.Error("street 加载失败: " + err.Error())
		return 1
	}
	svc := recall.New(db, recallConfig())
	checked, bad := 0, 0
	offset := 30.0 / 111320.0 // 30 米纬度偏移
	for _, id := range ids {
		streets, err := db.FetchStreets(ctx, []int64{id})
		if err != nil || len(streets) == 0 {
			continue
		}
		s := streets[0]
		if len(s.Polyline) < 2 {
			continue
		}
		v := s.Polyline[len(s.Polyline)/2]
		p := entity.LatLng{Lng: v[0], Lat: v[1] + offset}
		checked++
		cands, err := svc.Recall(ctx, p, 50)
		if err != nil {
			ctx.Error("recall 失败: " + err.Error())
			bad++
			continue
		}
		found := false
		for _, c := range cands {
			if c.EType == entity.ETypeStreet && c.EntityID == id {
				found = true
			}
		}
		if !found {
			bad++
			ctx.Error(fmt.Sprintf("街道召回缺失: id=%d name=%s pt=(%v,%v)",
				id, s.Name, p.Lng, p.Lat))
		}
	}
	if checked == 0 {
		ctx.Info("街道召回自检: 无样本（空库？跳过）")
		return 0
	}
	ctx.Info(fmt.Sprintf("街道 30m 近旁召回完备性: %d 样本, 缺失 %d", checked, bad))
	if bad > 0 {
		return 1
	}
	return 0
}

// 采样上限（全国量级下自检时长可控）。
const (
	sampleAOI    = 300
	sampleStreet = 300
)

func recallConfig() recall.Config {
	c := services.ServiceConfig()
	return c.Recall
}

