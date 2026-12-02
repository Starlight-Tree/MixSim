package main

// チャットの回答に出す数値の書き方。今の画面の JS（toLocaleString・toFixed・Math.round）と同じ文字になるように作る。
// 値と表示の文字列の両方を Go が返すので（書式を 2 か所に持たない）、ここが表示の正本になる。

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// jsRound は、JavaScript の Math.round（ちょうど .5 は大きいほうへ）。
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	floor := math.Floor(x)
	if x-floor >= 0.5 {
		return floor + 1
	}
	return floor
}

// localeNumber は、toLocaleString("ja-JP", {minimumFractionDigits, maximumFractionDigits}) と同じ文字。
// 値の最短の 10 進表現を、文字のまま四捨五入する（Node 26.13.1 と比べて、境目を集めた値でも一致した。丸めの途中で 2 進の誤差を持ち込まない）。
// 桁区切りは 3 桁ごとの「,」。
func localeNumber(v float64, minFraction, maxFraction int) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 0) {
		if v < 0 {
			return "-∞"
		}
		return "∞"
	}
	negative := v < 0
	whole, fraction, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'f', -1, 64), ".")
	for len(fraction) <= maxFraction {
		fraction += "0"
	}
	digits := []byte(whole + fraction[:maxFraction])
	if fraction[maxFraction] >= '5' {
		i := len(digits) - 1
		for ; i >= 0 && digits[i] == '9'; i-- {
			digits[i] = '0'
		}
		if i < 0 {
			digits = append([]byte{'1'}, digits...)
		} else {
			digits[i]++
		}
	}
	whole = string(digits[:len(digits)-maxFraction])
	fraction = string(digits[len(digits)-maxFraction:])
	for len(fraction) > minFraction && strings.HasSuffix(fraction, "0") {
		fraction = fraction[:len(fraction)-1]
	}
	text := groupThousands(whole)
	if fraction != "" {
		text += "." + fraction
	}
	if negative {
		text = "-" + text
	}
	return text
}

// fixedText は、小数をちょうど digits 桁にそろえる書き方（画面の formatFixed）。
func fixedText(v float64, digits int) string { return localeNumber(v, digits, digits) }

// plainNumber は、小数 3 桁までで、末尾の 0 を付けない書き方（画面の plainNumber と、引数なしの toLocaleString）。
func plainNumber(v float64) string { return localeNumber(v, 0, 3) }

func groupThousands(whole string) string {
	if len(whole) <= 3 {
		return whole
	}
	var b strings.Builder
	lead := len(whole) % 3
	if lead > 0 {
		b.WriteString(whole[:lead])
	}
	for i := lead; i < len(whole); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(whole[i : i+3])
	}
	return b.String()
}

// jsToFixed は、JavaScript の Number.prototype.toFixed。値の 2 進の正確な値を丸める（ちょうど真ん中は大きいほうへ）ので、
// localeNumber とは違う文字になることがある（例: 0.125.toFixed(2) は "0.13"、1.005.toFixed(2) は "1.00"）。
func jsToFixed(v float64, digits int) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 0) {
		if v < 0 {
			return "-Infinity"
		}
		return "Infinity"
	}
	negative := v < 0
	exact := new(big.Rat).SetFloat64(math.Abs(v))
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	exact.Mul(exact, new(big.Rat).SetInt(scale))
	exact.Add(exact, big.NewRat(1, 2))
	n := new(big.Int).Quo(exact.Num(), exact.Denom()).String()
	for len(n) <= digits {
		n = "0" + n
	}
	text := n
	if digits > 0 {
		text = n[:len(n)-digits] + "." + n[len(n)-digits:]
	}
	if negative {
		text = "-" + text
	}
	return text
}

// numberText は、JavaScript の String(number)（テンプレートに数値をそのまま入れたときの文字）。範囲の外の指数表記は使わない。
func numberText(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// localeSignificant は、toLocaleString("ja-JP", {maximumSignificantDigits: digits}) と同じ文字（最短の 10 進表現を、文字のまま四捨五入する）。
func localeSignificant(v float64, digits int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return localeNumber(v, 0, 0)
	}
	if v == 0 {
		return "0"
	}
	negative := v < 0
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(math.Abs(v), 'e', -1, 64), "e")
	exp, _ := strconv.Atoi(exponent)
	digitsText := strings.Replace(mantissa, ".", "", 1)
	if len(digitsText) > digits {
		roundUp := digitsText[digits] >= '5'
		digitsText = digitsText[:digits]
		if roundUp {
			b := []byte(digitsText)
			i := len(b) - 1
			for ; i >= 0 && b[i] == '9'; i-- {
				b[i] = '0'
			}
			if i < 0 {
				b = append([]byte{'1'}, b...)
				exp++
				b = b[:len(b)-1]
			} else {
				b[i]++
			}
			digitsText = string(b)
		}
	}
	// 数字の列と指数から、10 進の文字にする
	point := exp + 1 // 小数点の位置（数字の列の先頭から数えた桁）
	var whole, fraction string
	switch {
	case point <= 0:
		whole, fraction = "0", strings.Repeat("0", -point)+digitsText
	case point >= len(digitsText):
		whole, fraction = digitsText+strings.Repeat("0", point-len(digitsText)), ""
	default:
		whole, fraction = digitsText[:point], digitsText[point:]
	}
	fraction = strings.TrimRight(fraction, "0")
	text := groupThousands(whole)
	if fraction != "" {
		text += "." + fraction
	}
	if negative {
		text = "-" + text
	}
	return text
}

// calcNumber は、式を計算し直すと表の量になる桁（有効数字 5 桁）。
func calcNumber(v float64) string { return localeSignificant(v, 5) }
