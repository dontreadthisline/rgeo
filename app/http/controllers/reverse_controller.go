package controllers

import (
	"strconv"

	"github.com/goravel/framework/contracts/http"

	"rgeo/app/services"
	"rgeo/internal/rgeo"
)

// ReverseController GET /v1/reverse 反查控制器。
type ReverseController struct{}

// NewReverseController 构造。
func NewReverseController() *ReverseController {
	return &ReverseController{}
}

// Reverse 处理反查请求。
// 参数：lng, lat（必填）、coord_type（wgs84|gcj02，默认 wgs84）、radius（米）、num（返回条数）。
func (r *ReverseController) Reverse(ctx http.Context) http.Response {
	req, err := parseRequest(ctx)
	if err != nil {
		return ctx.Response().Json(http.StatusBadRequest, http.Json{
			"status": "ERR",
			"error":  err.Error(),
		})
	}

	svc, err := services.Rgeo()
	if err != nil {
		return ctx.Response().Json(http.StatusInternalServerError, http.Json{
			"status": "ERR",
			"error":  "storage unavailable: " + err.Error(),
		})
	}

	result, err := svc.Reverse(ctx.Context(), req)
	if err != nil {
		return ctx.Response().Json(http.StatusInternalServerError, http.Json{
			"status": "ERR",
			"error":  err.Error(),
		})
	}
	return ctx.Response().Json(http.StatusOK, http.Json{
		"status": "OK",
		"data":   result,
	})
}

// Healthz GET /healthz。
func (r *ReverseController) Healthz(ctx http.Context) http.Response {
	return ctx.Response().Json(http.StatusOK, http.Json{"status": "OK"})
}

func parseRequest(ctx http.Context) (rgeo.ReverseRequest, error) {
	var req rgeo.ReverseRequest

	lng, err := strconv.ParseFloat(ctx.Request().Query("lng", ""), 64)
	if err != nil {
		return req, errParam("lng 必填且为浮点数")
	}
	lat, err := strconv.ParseFloat(ctx.Request().Query("lat", ""), 64)
	if err != nil {
		return req, errParam("lat 必填且为浮点数")
	}
	if lng < -180 || lng > 180 || lat < -90 || lat > 90 {
		return req, errParam("坐标超出范围")
	}

	req.Lng, req.Lat = lng, lat
	req.CoordType = ctx.Request().Query("coord_type", "wgs84")
	if req.CoordType != "wgs84" && req.CoordType != "gcj02" {
		return req, errParam("coord_type 仅支持 wgs84/gcj02")
	}

	if s := ctx.Request().Query("radius", ""); s != "" {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || v <= 0 || v > 2000 {
			return req, errParam("radius 取值 (0, 2000]")
		}
		req.Radius = v
	}
	if s := ctx.Request().Query("num", ""); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v <= 0 || v > 50 {
			return req, errParam("num 取值 (0, 50]")
		}
		req.MaxNum = v
	}
	return req, nil
}

func errParam(msg string) error {
	return &paramError{msg: msg}
}

type paramError struct{ msg string }

func (e *paramError) Error() string { return e.msg }
