// for http
package basetool

import (
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wwqdrh/gokit/logger"
)

type ReqType uint8

const (
	Nil ReqType = iota
	JSON
	XML
	Form
	Query
	FormPost
	FormMultipart
	ProtoBuf
	MsgPack
	YAML
	Uri
	Header
	TOML
)

const (
	MIMEJSON              = "application/json"
	MIMEHTML              = "text/html"
	MIMEXML               = "application/xml"
	MIMEXML2              = "text/xml"
	MIMEPlain             = "text/plain"
	MIMEPOSTForm          = "application/x-www-form-urlencoded"
	MIMEMultipartPOSTForm = "multipart/form-data"
	MIMEPROTOBUF          = "application/x-protobuf"
	MIMEMSGPACK           = "application/x-msgpack"
	MIMEMSGPACK2          = "application/msgpack"
	MIMEYAML              = "application/x-yaml"
	MIMETOML              = "application/toml"
)

func NewReqType(mode string) ReqType {
	switch mode {
	case "query":
		return Query
	case "form":
		return Form
	case "json":
		return JSON
	case "header":
		return Header
	case "uri":
		return Uri
	default:
		return Query
	}
}

func (t ReqType) String() string {
	switch t {
	case Query:
		return "query"
	case Form:
		return "form"
	case XML:
		return "xml"
	case JSON:
		return "json"
	case Uri:
		return "uri"
	default:
		return ""
	}
}

var DefaultDynamcHandler = IDynamcHandler{}

type IDynamcHandler struct {
	Name     string
	Type     string
	Mode     ReqType
	Required bool
	Default  interface{}
	Validate string
	visited  bool

	children []*IDynamcHandler // only for json mode
}

// FromJsonStr from json str to
func (r IDynamcHandler) FromJsonData(data map[string]interface{}, validate map[string]interface{}) []*IDynamcHandler {
	res := []*IDynamcHandler{}
	for key, val := range data {
		curvalidatestr := ""
		nextvalidate := map[string]interface{}{}
		if validate[key] != nil {
			switch v := validate[key].(type) {
			case string:
				curvalidatestr = v
			case map[string]interface{}:
				nextvalidate = v
				if v := v["_"]; v != nil {
					if v, ok := v.(string); ok {
						curvalidatestr = v
					}
				}
			}
		}

		switch v := val.(type) {
		case string:
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "string",
				Mode:     JSON,
				Validate: curvalidatestr,
			})
		case int64, int32, int, uint64, uint32, uint:
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "int",
				Mode:     JSON,
				Validate: curvalidatestr,
			})
		case float64, float32:
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "float",
				Mode:     JSON,
				Validate: curvalidatestr,
			})
		case bool:
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "bool",
				Mode:     JSON,
				Validate: curvalidatestr,
			})
		case map[string]interface{}:
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "-",
				Mode:     JSON,
				Validate: curvalidatestr,
				children: r.FromJsonData(v, nextvalidate),
			})
		case []map[string]interface{}:
			if len(v) == 0 {
				continue
			}
			res = append(res, &IDynamcHandler{
				Name:     key,
				Type:     "array",
				Mode:     JSON,
				Validate: curvalidatestr,
				children: r.FromJsonData(v[0], nextvalidate),
			})
		case []interface{}:
			if len(v) == 0 {
				continue
			}
			if vMap, ok := v[0].(map[string]interface{}); ok {
				res = append(res, &IDynamcHandler{
					Name:     key,
					Type:     "array",
					Mode:     JSON,
					Validate: curvalidatestr,
					children: r.FromJsonData(vMap, nextvalidate),
				})
			}
		}
	}
	return res
}

func (r IDynamcHandler) BuildModel(prefix string, request []*IDynamcHandler) (*Instance, string) {
	sort.Slice(request, func(i, j int) bool {
		return request[i].Name < request[j].Name
	})

	var contentType string

	mod := NewBuilder()
	for _, item := range request {
		if item.visited {
			continue
		}
		item.visited = true

		var tag string

		itemName := strings.TrimLeft(item.Name, prefix)
		if itemName == "" {
			continue
		}
		if itemName[0] == '.' {
			itemName = itemName[1:]
		}

		validatestr := item.Validate
		nextvalidate := map[string]interface{}{}
		if err := json.Unmarshal([]byte(item.Validate), &nextvalidate); err != nil {
			logger.DefaultLogger.Debug(err.Error())
		}
		// tag 双引号内的值必须做 interpreted-string 转义：validate 里的正则
		// 元字符（\d/\w/\s）和描述里的双引号如果不转义，reflect.StructTag.Get /
		// strconv.Unquote 会解析失败，swagger 生成阶段直接 panic 导致服务起不来。
		nameTagVal := escapeTagValue(itemName)
		validateTagVal := escapeTagValue(item.Validate)

		switch item.Mode {
		case Query:
			tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "query", nameTagVal, validateTagVal)
		case Form:
			tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "form", nameTagVal, validateTagVal)
			if contentType == "" {
				contentType = MIMEMultipartPOSTForm
			}
		case Header:
			tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "header", nameTagVal, validateTagVal)
		case Uri:
			tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "uri", nameTagVal, validateTagVal)
		case JSON:
			if len(nextvalidate) == 0 {
				// plain text
				tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "form", nameTagVal, escapeTagValue(validatestr))
			} else {
				// json text
				if v := nextvalidate["_"]; v != nil {
					if v, ok := v.(string); ok {
						tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "form", nameTagVal, escapeTagValue(v))
					}
				}
			}
			if contentType != "" {
				contentType = MIMEJSON
			}
		default:
			tag = fmt.Sprintf(`%s:"%s" validate:"%s"`, "form", nameTagVal, validateTagVal)
		}
		if item.Required {
			tag += ` required:"true"` // ✅ 修复：双引号包裹 true
		}
		if item.Default != nil {
			tag += fmt.Sprintf(` default:"%v"`, escapeTagValue(fmt.Sprint(item.Default))) // ✅ 修复：双引号包裹值
		}

		switch item.Type {
		case "datetime":
			mod = mod.AddDatetime(itemName, tag)
		case "date":
			mod = mod.AddDate(itemName, tag)
		case "string":
			mod = mod.AddString(itemName, tag)
		case "[]string":
			mod = mod.AddStringArray(itemName, tag)
		case "int", "number":
			mod = mod.AddInt64(itemName, tag)
			item.Default, _ = strconv.ParseInt(fmt.Sprint(item.Default), 10, 64)
		case "[]int", "[]number":
			mod = mod.AddInt64Array(itemName, tag)
		case "float":
			mod = mod.AddFloat64(itemName, tag)
		case "[]float":
			mod = mod.AddFloat64Array(itemName, tag)
		case "bool":
			mod = mod.AddBool(itemName, tag)
		case "[]bool":
			mod = mod.AddBoolArray(itemName, tag)
		case "file":
			f := &multipart.FileHeader{}
			mod = mod.AddStruct(itemName, f, tag, false)
		case "[]file":
			mod = mod.AddStruct(itemName, []*multipart.FileHeader{}, tag, false)
		case "object":
			m, _ := r.BuildModelByPrefix(item.Name, request)
			mod = mod.AddStruct(itemName, reflect.New(m.Type()).Elem().Interface(), tag, false)
		case "json":
			// json@ 参数解析为整体 JSON 对象（map[string]interface{}）：
			// 配合 writeLuaType 的 json case，lua ctx.req 直接拿到 lua table，
			// 修复 map 被 fmt.Sprint 成 "map[k:v]" 字符串导致 lua 无法使用的问题
			mod = mod.AddObject(itemName, tag)
		case "[]object":
			m, _ := r.BuildModelByPrefix(item.Name, request)
			mod = mod.AddStruct(itemName, reflect.Zero(reflect.SliceOf(m.Type())).Interface(), tag, false)
		default:
			// maybe a json mod
			if len(item.children) > 0 {
				if item.Type == "array" {
					m, _ := r.BuildModel("", item.children)
					mod = mod.AddStruct(itemName, reflect.Zero(reflect.SliceOf(m.Type())).Interface(), tag, false)
				} else {
					m, _ := r.BuildModel("", item.children)
					mod = mod.AddStruct(itemName, reflect.New(m.Type()).Elem().Interface(), tag, false)
				}
				continue
			}

			var jsondata map[string]interface{}
			if err := json.Unmarshal([]byte(item.Type), &jsondata); err == nil {
				m, _ := r.BuildModel("", r.FromJsonData(jsondata, nextvalidate))
				mod = mod.AddStruct(itemName, reflect.New(m.Type()).Elem().Interface(), tag, false)
				continue
			}

			// todo the []map[string]interface{} type
			var jsondataArr []map[string]interface{}
			if err := json.Unmarshal([]byte(item.Type), &jsondataArr); err == nil && len(jsondataArr) == 1 {
				m, _ := r.BuildModel("", r.FromJsonData(jsondataArr[0], nextvalidate))
				mod = mod.AddStruct(itemName, reflect.Zero(reflect.SliceOf(m.Type())).Interface(), tag, false)
				continue
			}

			logger.DefaultLogger.Warn("不支持该数据类型")
		}
	}
	ins := mod.Build().New()
	for _, item := range request {
		if item.Default != nil {
			ins.SetDefaultValue(item.Name, item.Default)
		}
	}
	return ins, contentType
}

func (r IDynamcHandler) BuildModelByPrefix(prefix string, request []*IDynamcHandler) (*Instance, string) {
	handles := []*IDynamcHandler{}
	for _, item := range request {
		if item.visited {
			continue
		}
		if strings.HasPrefix(item.Name, prefix) {
			curname := strings.TrimLeft(item.Name, prefix)
			if strings.HasPrefix(curname, ".") {
				handles = append(handles, item)
			}
		}
	}
	return r.BuildModel(prefix, handles)
}

func (r IDynamcHandler) BindValue(request []*IDynamcHandler, getVal func(item *IDynamcHandler) (interface{}, error)) (*Instance, error) {
	res, _ := r.BuildModel("", request)
	// var errs error
	for _, item := range request {
		val, err := getVal(item)
		if err != nil {
			if err.Error() == "NOVALUE" {
				if item.Default == nil || fmt.Sprint(item.Default) == "0" {
					res.SetNoValue(item.Name)
					continue
				} else {
					res.SetDefaultValue(item.Name, item.Default)
					continue
				}
			} else {
				return nil, err
			}
		}
		// if errs != nil {
		// 	return nil, errs
		// }

		switch item.Type {
		case "string":
			res.SetValue(item.Name, fmt.Sprint(val))
		case "json":
			// JSON 对象原样存储（GetReq JSON 分支返回已解析的 map/[]interface{}），
			// 不做 fmt.Sprint 字符串化——字符串化会让 lua 侧无法还原结构
			res.SetValue(item.Name, val)
		case "[]string":
			if cv, ok := val.([]string); ok {
				res.SetValue(item.Name, cv)
				continue
			} else if cv, ok := val.([]interface{}); ok {
				curs := []string{}
				for _, item := range cv {
					curs = append(curs, fmt.Sprint(item))
				}
				res.SetValue(item.Name, curs)
				continue
			}
			logger.DefaultLogger.Warn("not a []string type")
		case "int", "number":
			s := fmt.Sprint(val)
			// 尝试解析为 int64
			cv, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				// 若解析失败，尝试解析为 float64（支持科学计数法）
				fv, ferr := strconv.ParseFloat(s, 64)
				if ferr != nil {
					// 既不是整数也不是浮点数/科学计数法，记录警告
					logger.DefaultLogger.Warnx("%s not a number", nil, s)
				} else {
					// 将浮点数转换为 int64（根据需求：直接截断小数部分）
					cv = int64(fv)
					res.SetValue(item.Name, cv)
				}
			} else {
				res.SetValue(item.Name, cv)
			}
		case "[]int", "[]number":
			if cv, ok := val.([]int64); ok {
				res.SetValue(item.Name, cv)
				continue
			} else if cv, ok := val.([]int32); ok {
				int64Slice := make([]int64, len(cv))
				for i, item := range cv {
					int64Slice[i] = int64(item)
				}
				res.SetValue(item.Name, int64Slice)
				continue
			} else if cv, ok := val.([]int); ok {
				int64Slice := make([]int64, len(cv))
				for i, item := range cv {
					int64Slice[i] = int64(item)
				}
				res.SetValue(item.Name, int64Slice)
				continue
			} else if cv, ok := val.([]interface{}); ok {
				curs := []int64{}
				for _, item := range cv {
					if vint, ok := item.(int); ok {
						curs = append(curs, int64(vint))
					} else if vint, ok := item.(int64); ok {
						curs = append(curs, vint)
					} else if vint, ok := item.(float64); ok {
						curs = append(curs, int64(vint))
					}
				}
				res.SetValue(item.Name, curs)
				continue
			}
			logger.DefaultLogger.Warn("not a []string type")
		case "float":
			if cv, ok := val.(float64); !ok {
				logger.DefaultLogger.Warn("not a float")
				res.SetValue(item.Name, float64(0))
			} else {
				res.SetValue(item.Name, cv)
			}
		case "[]float":
			if cv, ok := val.([]float64); ok {
				res.SetValue(item.Name, cv)
				continue
			} else if cv, ok := val.([]interface{}); ok {
				curs := []float64{}
				for _, item := range cv {
					if vint, ok := item.(float64); ok {
						curs = append(curs, vint)
					}
				}
				res.SetValue(item.Name, curs)
				continue
			}
			logger.DefaultLogger.Warn("not a []float type")
		case "bool":
			if cv, ok := val.(bool); ok {
				res.SetValue(item.Name, cv)
				continue
			}
			if cv, ok := val.(string); ok {
				if cv == "true" {
					res.SetValue(item.Name, true)
					continue
				} else if cv == "false" {
					res.SetValue(item.Name, false)
					continue
				}
			}
			logger.DefaultLogger.Warn("not a bool")
		case "[]bool":
			if cv, ok := val.([]bool); ok {
				res.SetValue(item.Name, cv)
				continue
			} else if cv, ok := val.([]interface{}); ok {
				curs := []bool{}
				for _, item := range cv {
					if vint, ok := item.(bool); ok {
						curs = append(curs, vint)
					}
				}
				res.SetValue(item.Name, curs)
				continue
			}
			logger.DefaultLogger.Warn("not a []bool type")
		case "file":
			if cv, ok := val.(*multipart.FileHeader); ok {
				res.SetValue(item.Name, cv)
				continue
			}
			logger.DefaultLogger.Warn("not a file type")
		case "[]file":
			if cv, ok := val.([]*multipart.FileHeader); ok {
				res.SetValue(item.Name, cv)
				continue
			}
			logger.DefaultLogger.Warn("not a []file type")
		case "datetime", "date":
			// 默认是以秒为单位
			switch cv := val.(type) {
			case int64:
				res.SetValue(item.Name, time.Unix(int64(cv), 0))
			case int:
				res.SetValue(item.Name, time.Unix(int64(cv), 0))
			case float64:
				res.SetValue(item.Name, time.Unix(int64(cv), 0))
			case string:
				// 如果是纯数字字符串
				if val, err := strconv.ParseInt(cv, 10, 64); err == nil {
					if len(cv) > 10 {
						val /= int64(math.Pow10(len(cv) - 10))
					} else if len(cv) < 10 {
						val *= int64(math.Pow10(10 - len(cv)))
					}
					res.SetValue(item.Name, time.Unix(int64(val), 0))
				} else if item.Type == "date" {
					t, err := time.Parse("2006-01-02", cv)
					if err != nil {
						// 还可以添加其他格式尝试，如：
						// t, err = time.Parse("2006-01-02 15:04:05", cv)
						logger.DefaultLogger.Warn("Failed to parse time string: " + cv + ", error: " + err.Error())
					} else {
						// 对于只有日期的字符串，设置时间为当天的 00:00:00
						res.SetValue(item.Name, t)
					}
				} else if item.Type == "datetime" {
					t, err := time.Parse(time.RFC3339, cv)
					if err == nil {
						res.SetValue(item.Name, t)
						continue
					}

					t, err = time.Parse("2006-01-02 15:04:05", cv)
					if err == nil {
						res.SetValue(item.Name, t)
						continue
					}
				}
			}
		}
	}

	return res, nil
}

// escapeTagValue 转义 struct tag 双引号内的值。
// struct tag 的 value 走 strconv.Unquote（interpreted string 语义），
// 反斜杠必须是合法转义序列、双引号必须转义，否则 reflect.StructTag.Get
// 解析失败。典型场景：validate 里写正则 `^\d{2}:\d{2}$`、description 带引号。
func escapeTagValue(s string) string {
	if !strings.ContainsAny(s, "\\\"\n\r\t") {
		return s
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	// 换行/制表符等控制字符在 tag 字面量里同样非法（reflect 会判为 malformed tag）
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	return s
}
