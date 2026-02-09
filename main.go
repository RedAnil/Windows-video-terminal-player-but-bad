package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"github.com/u2takey/ffmpeg-go"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

type TextConverter struct {
	FrameAmount   int
	FrameDuration time.Duration
	ClearCommand  exec.Cmd
}

const halfBlockUpper = "\u2580"
const backGroundCode = "48"
const textColorCode = "38"

func NewTextConverter() *TextConverter {
	var converter TextConverter
	converter.FrameAmount = 0
	switch runtime.GOOS {
	case "linux":
		converter.ClearCommand = *exec.Command("clear")
		break
	case "darwin":
		converter.ClearCommand = *exec.Command("clear")
		break
	case "windows":
		converter.ClearCommand = *exec.Command("cmd", "/c", "cls")
		break
	default:
		panic("not supported")
	}
	return &converter
}

func (this TextConverter) Check(err error) {
	if err != nil {
		panic(err)
	}
}

func (this TextConverter) Clear() {
	cmd := this.ClearCommand
	cmd.Stdout = os.Stdout
	cmd.Run()
}

func (this TextConverter) GetSize(sInput string) int {
	var out bytes.Buffer
	var stdErr bytes.Buffer
	args := []string{"-v", "error", "-select_streams", "v", "-of", "default=noprint_wrappers=1:nokey=1", "-show_entries", "stream=width,height", sInput}
	cmd := exec.Command("ffprobe", args...)
	cmd.Stdout = &out
	cmd.Stderr = &stdErr
	if err := cmd.Run(); err != nil {
		panic(stdErr.String() + err.Error())
	}

	aOutputMap := this.getIntMapFromString(out.String(), 2)
	return aOutputMap[0] * (aOutputMap[1] / 2)
}

func (this TextConverter) GetFps(sInput string) int {
	var out bytes.Buffer
	var stdErr bytes.Buffer
	args := []string{"-v", "error", "-select_streams", "v", "-of", "default=noprint_wrappers=1:nokey=1", "-show_entries", "stream=r_frame_rate", sInput}
	cmd := exec.Command("ffprobe", args...)
	cmd.Stdout = &out
	cmd.Stderr = &stdErr
	if err := cmd.Run(); err != nil {
		panic(stdErr.String() + err.Error())
	}

	aDevideMap := this.getIntMapFromString(out.String(), 2)
	return aDevideMap[0] / aDevideMap[1]
}

func (this TextConverter) getFrameAmount(sInput string) int {
	var out bytes.Buffer
	var stdErr bytes.Buffer
	args := []string{"-v", "error", "-select_streams", "v", "-of", "default=noprint_wrappers=1:nokey=1", "-show_entries", "stream=nb_frames", sInput}
	cmd := exec.Command("ffprobe", args...)
	cmd.Stdout = &out
	cmd.Stderr = &stdErr
	if err := cmd.Run(); err != nil {
		panic(stdErr.String() + err.Error())
	}
	return this.getIntMapFromString(out.String(), 1)[0]
}

func (this TextConverter) getIntMapFromString(sInput string, iExpectedLength ...int) []int {
	var aOuput []int
	iBeginIndex := -1
	iLength := len(sInput) - 1
	var iActualLength int
	for i, v := range sInput {
		if v >= 48 && v <= 57 {
			if iBeginIndex < 0 {
				iBeginIndex = i
			}
			if iLength == i {
				iOutput, err := strconv.Atoi(sInput[iBeginIndex:i])
				this.Check(err)
				aOuput = append(aOuput, iOutput)
				iActualLength++
			}
		} else {
			if iBeginIndex >= 0 {
				iOutput, err := strconv.Atoi(sInput[iBeginIndex:i])
				this.Check(err)
				aOuput = append(aOuput, iOutput)
				iBeginIndex = -1
				iActualLength++
			}
		}
	}

	if len(iExpectedLength) > 0 {
		return aOuput[:iExpectedLength[0]]
	}
	return aOuput
}
func (this *TextConverter) bufferedPlayVideoAsText(sInput string) {
	fps := this.GetFps(sInput)
	this.FrameDuration = time.Duration(1000/fps) * time.Millisecond
	this.FrameAmount = this.getFrameAmount(sInput)

	frames := make(chan bytes.Buffer, 8)

	buf := bytes.NewBuffer(nil)
	err := ffmpeg_go.Input(sInput).
		Output("pipe:", ffmpeg_go.KwArgs{"format": "image2pipe", "vcodec": "png"}).
		WithOutput(buf).
		Run()
	this.Check(err)

	go this.StartConvertingImgToText(buf, frames)

	f := bufio.NewWriterSize(os.Stdout, this.GetSize(sInput))
	expectedDuration := time.Duration(float64(this.getFrameAmount(sInput)) * float64(this.FrameDuration))
	beginTime := time.Now()

	this.Clear()
	for frame := range frames {
		startTime := time.Now()

		f.Write(frame.Bytes())
		f.Flush()
		this.Check(err)

		//f.WriteString("\u001B[0;0H")
		//f.WriteString(fmt.Sprintf("Current Frame Len: %v\nDuration Since Last frame: %v\nexpected duration: %v", frame.Len(), this.FrameDuration-time.Now().Sub(startTime), this.FrameDuration))
		//f.Flush()
		time.Sleep(this.FrameDuration - time.Now().Sub(startTime))
	}

	f.WriteString("\\033[?25h\u001B[0m" + fmt.Sprintf("\n\nExpected duration: %v, actual duration %v\nDiff: %v", expectedDuration, time.Now().Sub(beginTime), expectedDuration-time.Now().Sub(beginTime)))
	f.Flush()
}

func (this TextConverter) ConvertImgToTxt(img image.Image, frames chan bytes.Buffer, currentFrame int, neededFrame *int) {
	var bounds = img.Bounds()
	var buffer bytes.Buffer
	var cachedColors = make(map[string]string)
	var dividedFrameDuration = this.FrameDuration / 4
	var currentColor color.Color
	buffer.WriteString("\033[0;0H")
	currentColor = img.At(0, 0)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 2 { // To offset the squished look
		var lineBuffer bytes.Buffer
		for x := bounds.Min.X; x < bounds.Max.X; x++ {

			c := img.At(x, y)
			if !this.isSameColor(currentColor, c) {
				currentColor = c
				r, g, b, _ := c.RGBA()

				var key = fmt.Sprintf("%v;%v;%v", r>>8, g>>8, b>>8)
				var colorValue string
				if val, ok := cachedColors[key]; ok {
					colorValue = val
				} else {
					colorValue = fmt.Sprintf("\x1b[48;2;%vm", key)
					cachedColors[key] = colorValue
				}
				lineBuffer.WriteString(colorValue)
			}
			lineBuffer.WriteString(" ")
		}
		lineBuffer.WriteString("\n")
		buffer.WriteString(lineBuffer.String())
	}

	for currentFrame < *neededFrame {
		time.Sleep(dividedFrameDuration)
	}
	frames <- buffer
	*neededFrame++
}

func (this TextConverter) isSameColor(c1, c2 color.Color) bool {
	r1, g1, b1, _ := c1.RGBA()
	r2, g2, b2, _ := c2.RGBA()
	return r1>>8 == r2>>8 && g1>>8 == g2>>8 && b1>>8 == b2>>8
}

func (this TextConverter) StartConvertingImgToText(buf *bytes.Buffer, frames chan bytes.Buffer) {
	var currentFrame = 0
	var neededFrame = 0
	var dividedFrameDuration = this.FrameDuration / 4 // so no busy waiting lol
	for {
		img, err := png.Decode(buf)
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				for neededFrame < currentFrame {
					if len(frames) == 0 {
						break
					}
					time.Sleep(dividedFrameDuration)
				}
				break
			} else {
				panic(err)
			}
		}
		for currentFrame-neededFrame > 8 {
			time.Sleep(dividedFrameDuration)
		}
		go this.ConvertImgToTxt(img, frames, currentFrame, &neededFrame)
		if currentFrame < this.FrameAmount {
			currentFrame++
		}
	}
	close(frames)
}

func (this TextConverter) StartConvertingFramesButBad(input string, frames chan bytes.Buffer) {
	fmt.Println("start")
	var currentFrame = 0
	var neededFrame = 0
	var dividedFrameDuration = this.FrameDuration / 4 // so no busy waiting lol
	var framesToConvert = 8

	buf := bytes.NewBuffer(nil)

	for currentFrame <= this.FrameAmount {

		if currentFrame+framesToConvert > this.FrameAmount {
			framesToConvert = this.FrameAmount - currentFrame
		}

		err := ffmpeg_go.Input(input).
			Output("pipe:", ffmpeg_go.KwArgs{"format": "image2pipe", "vcodec": "png", "vframes": currentFrame + framesToConvert /*, "loglevel": "quiet" */}).
			WithOutput(buf).
			Run()
		this.Check(err)

		for {
			img, err := png.Decode(buf)
			if err != nil {
				if errors.Is(err, io.ErrUnexpectedEOF) {
					break
				}
				panic(err)
			}

			for currentFrame-neededFrame > 8 {
				time.Sleep(dividedFrameDuration)
			}

			go this.ConvertImgToTxt(img, frames, currentFrame, &neededFrame)
			currentFrame++
		}

		if buf.Len() > 0 {
			panic(buf.String())
		}
	}

	fmt.Println("done")
	close(frames)
}

func main() {
	video := NewTextConverter()
	video.bufferedPlayVideoAsText("badApple.mp4")
}
