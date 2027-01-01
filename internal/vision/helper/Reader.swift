// Lit le texte et les codes-barres d'une image ou d'un PDF, noircit les passages que la passerelle désigne, et reconnaît les noms de personnes d'une phrase.
// Une demande JSON par ligne sur l'entrée, une réponse JSON par ligne sur la sortie, rien sur le disque.
import CoreGraphics
import CoreText
import Foundation
import ImageIO
import NaturalLanguage
import PDFKit
import UniformTypeIdentifiers
import Vision

let maxPages = 60
let pageScale: CGFloat = 2
let maxPageSide: CGFloat = 2400
let scannedPageText = 16
let maxOutput = 3_500_000
let jpegQuality = 0.9
// Sous cette taille en pixels un repère ne se lit plus : le cache ne porte que ses premiers chiffres.
let smallestLabel: CGFloat = 8
let shortLabel = 4

struct Box: Decodable { let text: Int; let start: Int; let end: Int; let label: String }
struct Request: Decodable { let op: String; var data: String?; var pdf: Bool?; var boxes: [Box]?; var text: Int?; var texts: [String]? }
struct Person: Encodable { let text: Int; let value: String; let sure: Double }
struct Answer: Encodable { var texts: [String]?; var cells: [[[Int]]]?; var pages: [[Int]]?; var people: [Person]?; var exact: [Bool]?; var data: String?; var media: String?; var error: String? }
struct Failure: Error { let reason: String }

// Un texte lu sur une page, et la façon de retrouver les rectangles (0 à 1, origine en bas à gauche) d'un passage.
// Une case porte son début et sa longueur dans le texte, puis sa place en pixels (gauche, haut, largeur, hauteur).
struct Passage { let page: Int; let text: String; var image: CGImage?; var face = false; var cells: [[Int]] = []; let rects: (Range<Int>) -> [CGRect] }

func people(_ texts: [String]) -> [Person] {
	let tagger = NLTagger(tagSchemes: [.nameType])
	var found: [Person] = []
	for (index, text) in texts.enumerated() {
		tagger.string = text
		let whole = text.startIndex..<text.endIndex
		if let language = NLLanguageRecognizer.dominantLanguage(for: text) { tagger.setLanguage(language, range: whole) }
		tagger.enumerateTags(in: whole, unit: .word, scheme: .nameType, options: [.omitWhitespace, .omitPunctuation, .joinNames]) { tag, range in
			if tag == .personalName {
				let sure = tagger.tagHypotheses(at: range.lowerBound, unit: .word, scheme: .nameType, maximumCount: 3).0[NLTag.personalName.rawValue] ?? 0
				found.append(Person(text: index, value: String(text[range]), sure: sure))
			}
			return true
		}
	}
	return found
}

func recognize(_ image: CGImage, page: Int, codes withCodes: Bool = true) throws -> [Passage] {
	let words = VNRecognizeTextRequest()
	words.recognitionLevel = .accurate
	words.usesLanguageCorrection = false
	words.recognitionLanguages = ["fr-FR", "en-US"]
	let codes = VNDetectBarcodesRequest()
	codes.symbologies = [.qr, .aztec, .dataMatrix, .pdf417]
	try VNImageRequestHandler(cgImage: image).perform(withCodes ? [words, codes] : [words])

	let width = CGFloat(image.width), height = CGFloat(image.height)
	var rows: [[VNRecognizedTextObservation]] = []
	for line in (words.results ?? []).sorted(by: { $0.boundingBox.midY > $1.boundingBox.midY }) {
		if let last = rows.last?.last, abs(last.boundingBox.midY - line.boundingBox.midY) < min(last.boundingBox.height, line.boundingBox.height) / 2 {
			rows[rows.count - 1].append(line)
		} else {
			rows.append([line])
		}
	}
	var text = "", length = 0
	var segments: [(start: Int, count: Int, line: VNRecognizedText, box: CGRect)] = []
	for row in rows {
		var right: CGFloat?
		for line in row.sorted(by: { $0.boundingBox.minX < $1.boundingBox.minX }) {
			guard let read = line.topCandidates(1).first else { continue }
			if let right {
				let gap = (line.boundingBox.minX - right) * width > 2 * line.boundingBox.height * height ? "   " : " "
				text += gap
				length += gap.count
			}
			right = line.boundingBox.maxX
			let count = read.string.unicodeScalars.count
			segments.append((length, count, read, line.boundingBox))
			text += read.string
			length += count
		}
		text += "\n"
		length += 1
	}
	let cells = segments.map { segment in
		[segment.start, segment.count] + [segment.box.minX * width, (1 - segment.box.maxY) * height, segment.box.width * width, segment.box.height * height].map { Int($0.rounded()) }
	}
	var passages = [Passage(page: page, text: text, image: image, cells: cells) { range in
		segments.compactMap { segment in
			let low = max(range.lowerBound, segment.start), high = min(range.upperBound, segment.start + segment.count)
			guard low < high else { return nil }
			let scalars = segment.line.string.unicodeScalars
			let from = scalars.index(scalars.startIndex, offsetBy: low - segment.start)
			let to = scalars.index(scalars.startIndex, offsetBy: high - segment.start)
			return (try? segment.line.boundingBox(for: from..<to))?.boundingBox ?? segment.box
		}
	}]
	for code in codes.results ?? [] {
		if let payload = code.payloadStringValue { passages.append(Passage(page: page, text: payload) { _ in [code.boundingBox] }) }
	}
	return passages
}

func canvas(_ width: Int, _ height: Int) throws -> CGContext {
	guard let space = CGColorSpace(name: CGColorSpace.sRGB),
	      let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
	else { throw Failure(reason: "canvas") }
	return context
}

func cover(_ context: CGContext, _ rects: [CGRect], label: String, width: CGFloat, height: CGFloat) {
	var widest = CGRect.zero
	for rect in rects {
		let area = CGRect(x: rect.minX * width, y: rect.minY * height, width: rect.width * width, height: rect.height * height)
		let box = area.insetBy(dx: -area.height * 0.15, dy: -area.height * 0.12)
		context.setFillColor(CGColor(red: 0, green: 0, blue: 0, alpha: 1))
		context.fill(box)
		if box.width > widest.width { widest = box }
	}
	let room = { (text: String) in min(widest.height * 0.75, widest.width / (CGFloat(text.count) * 0.62)) }
	let digits = label.hasPrefix("SZ_") ? label.split(separator: "_").last.map { String($0.prefix(shortLabel)) } : nil
	let label = room(label) < smallestLabel ? digits ?? label : label
	let size = room(label)
	guard size >= 5 else { return }
	let attributes = [kCTFontAttributeName: CTFontCreateWithName("Menlo" as CFString, size, nil), kCTForegroundColorAttributeName: CGColor(red: 1, green: 1, blue: 1, alpha: 1)] as CFDictionary
	guard let string = CFAttributedStringCreate(nil, label as CFString, attributes) else { return }
	context.textPosition = CGPoint(x: widest.minX + size * 0.2, y: widest.midY - size * 0.35)
	CTLineDraw(CTLineCreateWithAttributedString(string), context)
}

// Six cases de large ne gardent rien d'un visage : l'agrandissement lissé donne un flou dont on ne revient pas.
func blur(_ context: CGContext, _ rects: [CGRect], width: CGFloat, height: CGFloat) throws {
	for rect in rects {
		guard let whole = context.makeImage() else { throw Failure(reason: "canvas") }
		let area = CGRect(x: rect.minX * width, y: rect.minY * height, width: rect.width * width, height: rect.height * height).integral
		guard let piece = whole.cropping(to: CGRect(x: area.minX, y: height - area.maxY, width: area.width, height: area.height)) else { continue }
		let small = try canvas(6, max(6, Int(6 * area.height / max(area.width, 1))))
		small.interpolationQuality = .high
		small.draw(piece, in: CGRect(x: 0, y: 0, width: small.width, height: small.height))
		guard let coarse = small.makeImage() else { throw Failure(reason: "canvas") }
		context.saveGState()
		context.clip(to: area)
		context.interpolationQuality = .high
		context.draw(coarse, in: area)
		context.restoreGState()
	}
}

func hide(_ context: CGContext, _ boxes: [Box], in passages: [Passage], width: CGFloat, height: CGFloat) throws {
	for box in boxes where passages[box.text].face { try blur(context, passages[box.text].rects(0..<0), width: width, height: height) }
	for box in boxes where !passages[box.text].face { cover(context, passages[box.text].rects(box.start..<box.end), label: box.label, width: width, height: height) }
}

func encode(_ image: CGImage, as type: UTType) throws -> Data {
	let data = NSMutableData()
	guard let out = CGImageDestinationCreateWithData(data, type.identifier as CFString, 1, nil) else { throw Failure(reason: "encoder") }
	CGImageDestinationAddImage(out, image, [kCGImageDestinationLossyCompressionQuality: jpegQuality] as CFDictionary)
	guard CGImageDestinationFinalize(out) else { throw Failure(reason: "encoder") }
	return data as Data
}

// Un fond transparent cache le texte noir ou le texte blanc selon ce qu'on met dessous : l'image est alors lue sur les deux.
func backgrounds(_ image: CGImage) throws -> [CGImage] {
	guard ![.none, .noneSkipFirst, .noneSkipLast].contains(image.alphaInfo) else { return [image] }
	let context = try canvas(image.width, image.height)
	let whole = CGRect(x: 0, y: 0, width: image.width, height: image.height)
	context.draw(image, in: whole)
	guard let pixels = context.data?.assumingMemoryBound(to: UInt8.self) else { throw Failure(reason: "canvas") }
	var clear = 0
	for y in 0..<context.height {
		for x in stride(from: 3, to: context.width * 4, by: 4) where pixels[y * context.bytesPerRow + x] < 128 { clear += 1 }
	}
	guard clear * 50 > image.width * image.height else { return [image] }
	return try [1, 0].map { shade in
		let context = try canvas(image.width, image.height)
		context.setFillColor(CGColor(red: shade, green: shade, blue: shade, alpha: 1))
		context.fill(whole)
		context.draw(image, in: whole)
		guard let flat = context.makeImage() else { throw Failure(reason: "canvas") }
		return flat
	}
}

// Relit un passage seul, agrandi : deux lectures qui diffèrent trahissent une valeur mal lue.
func reread(_ image: CGImage, _ rects: [CGRect]) throws -> String {
	let width = CGFloat(image.width), height = CGFloat(image.height)
	return try rects.map { rect in
		let area = CGRect(x: rect.minX * width, y: (1 - rect.maxY) * height, width: rect.width * width, height: rect.height * height)
		let around = area.insetBy(dx: -area.height, dy: -area.height * 0.4).integral.intersection(CGRect(x: 0, y: 0, width: width, height: height))
		guard let piece = image.cropping(to: around) else { return "" }
		let scale = max(1.5, min(3, 60 / max(area.height, 1)))
		let context = try canvas(Int(around.width * scale), Int(around.height * scale))
		let whole = CGRect(x: 0, y: 0, width: context.width, height: context.height)
		context.setFillColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
		context.fill(whole)
		context.interpolationQuality = .high
		context.draw(piece, in: whole)
		guard let large = context.makeImage() else { return "" }
		return try recognize(large, page: 0, codes: false)[0].text
	}.joined(separator: " ")
}

// Le rectangle de Vision va des sourcils au menton : il est élargi aux cheveux et au cou.
func faces(_ image: CGImage) throws -> [CGRect] {
	let request = VNDetectFaceRectanglesRequest()
	try VNImageRequestHandler(cgImage: image).perform([request])
	return (request.results ?? []).map { face in
		let box = face.boundingBox
		return CGRect(x: box.minX - box.width * 0.2, y: box.minY - box.height * 0.3, width: box.width * 1.4, height: box.height * 1.8)
			.intersection(CGRect(x: 0, y: 0, width: 1, height: 1))
	}
}

protocol Source { var passages: [Passage] { get set }; func sheet(_ page: Int) throws -> CGImage; func redacted(_ boxes: [Box]) throws -> (Data, String) }

struct Picture: Source {
	let image: CGImage
	let jpeg: Bool
	var passages: [Passage]

	init(_ data: Data) throws {
		guard let source = CGImageSourceCreateWithData(data as CFData, nil), CGImageSourceGetCount(source) > 0 else { throw Failure(reason: "image") }
		let facts = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any] ?? [:]
		let side = max(facts[kCGImagePropertyPixelWidth] as? Int ?? 0, facts[kCGImagePropertyPixelHeight] as? Int ?? 0)
		let turned = (facts[kCGImagePropertyOrientation] as? Int ?? 1) != 1
		let upright = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceThumbnailMaxPixelSize: side] as CFDictionary
		guard let read = turned ? CGImageSourceCreateThumbnailAtIndex(source, 0, upright) : CGImageSourceCreateImageAtIndex(source, 0, nil) else { throw Failure(reason: "image") }
		image = read
		jpeg = CGImageSourceGetType(source) as String? == UTType.jpeg.identifier
		passages = try backgrounds(read).flatMap { try recognize($0, page: 0) }
	}

	func sheet(_ page: Int) -> CGImage { image }

	func redacted(_ boxes: [Box]) throws -> (Data, String) {
		let context = try canvas(image.width, image.height)
		let width = CGFloat(image.width), height = CGFloat(image.height)
		context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
		try hide(context, boxes, in: passages, width: width, height: height)
		guard let result = context.makeImage() else { throw Failure(reason: "canvas") }
		if !jpeg {
			let png = try encode(result, as: .png)
			if png.count <= maxOutput { return (png, "image/png") }
		}
		return (try encode(result, as: .jpeg), "image/jpeg")
	}
}

struct Book: Source {
	let document: PDFDocument
	var passages: [Passage]

	static func size(_ page: PDFPage) -> CGSize {
		let bounds = page.bounds(for: .cropBox)
		return page.rotation % 180 == 0 ? bounds.size : CGSize(width: bounds.height, height: bounds.width)
	}

	static func render(_ page: PDFPage) throws -> CGContext {
		let size = size(page)
		let scale = min(pageScale, maxPageSide / max(size.width, size.height, 1))
		let context = try canvas(max(1, Int(size.width * scale)), max(1, Int(size.height * scale)))
		context.setFillColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
		context.fill(CGRect(x: 0, y: 0, width: context.width, height: context.height))
		context.saveGState()
		context.scaleBy(x: scale, y: scale)
		page.draw(with: .cropBox, to: context)
		context.restoreGState()
		return context
	}

	init(_ data: Data) throws {
		guard let read = PDFDocument(data: data), !read.isLocked else { throw Failure(reason: "pdf") }
		guard read.pageCount <= maxPages else { throw Failure(reason: "pages") }
		document = read
		var found: [Passage] = []
		for number in 0..<read.pageCount {
			guard let page = read.page(at: number) else { throw Failure(reason: "page") }
			let text = page.string ?? ""
			if text.trimmingCharacters(in: .whitespacesAndNewlines).count < scannedPageText {
				guard let image = try Book.render(page).makeImage() else { throw Failure(reason: "canvas") }
				found += try recognize(image, page: number)
				continue
			}
			let size = Book.size(page), upright = page.transform(for: .cropBox)
			found.append(Passage(page: number, text: text) { range in
				let scalars = text.unicodeScalars
				let from = scalars.index(scalars.startIndex, offsetBy: range.lowerBound), to = scalars.index(scalars.startIndex, offsetBy: range.upperBound)
				guard let selection = page.selection(for: NSRange(from..<to, in: text)) else { return [CGRect(x: 0, y: 0, width: 1, height: 1)] }
				return selection.selectionsByLine().map { line in
					let rect = line.bounds(for: page).applying(upright)
					return CGRect(x: rect.minX / size.width, y: rect.minY / size.height, width: rect.width / size.width, height: rect.height / size.height)
				}
			})
		}
		passages = found
	}

	func sheet(_ page: Int) throws -> CGImage {
		guard let read = document.page(at: page), let image = try Book.render(read).makeImage() else { throw Failure(reason: "page") }
		return image
	}

	func redacted(_ boxes: [Box]) throws -> (Data, String) {
		let data = NSMutableData()
		guard let consumer = CGDataConsumer(data: data), let out = CGContext(consumer: consumer, mediaBox: nil, nil) else { throw Failure(reason: "pdf") }
		for number in 0..<document.pageCount {
			guard let page = document.page(at: number) else { throw Failure(reason: "page") }
			let size = Book.size(page)
			var media = CGRect(origin: .zero, size: size)
			out.beginPage(mediaBox: &media)
			let here = boxes.filter { passages[$0.text].page == number }
			if here.isEmpty {
				page.draw(with: .cropBox, to: out)
			} else {
				let context = try Book.render(page)
				try hide(context, here, in: passages, width: CGFloat(context.width), height: CGFloat(context.height))
				guard let image = context.makeImage(), let packed = CGImageSourceCreateWithData(try encode(image, as: .jpeg) as CFData, nil), let flat = CGImageSourceCreateImageAtIndex(packed, 0, nil) else { throw Failure(reason: "canvas") }
				out.draw(flat, in: media)
			}
			out.endPage()
		}
		out.closePDF()
		return (data as Data, "application/pdf")
	}
}

@main
struct Reader {
	static var current: Source?

	static func answer(_ line: String) -> Answer {
		do {
			let request = try JSONDecoder().decode(Request.self, from: Data(line.utf8))
			switch request.op {
			case "warm":
				let context = try canvas(320, 64)
				cover(context, [CGRect(x: 0, y: 0, width: 1, height: 1)], label: "WARM UP", width: 320, height: 64)
				if let image = context.makeImage() { _ = try recognize(image, page: 0) }
				return Answer()
			case "read":
				current = nil
				guard let text = request.data, let data = Data(base64Encoded: text, options: .ignoreUnknownCharacters) else { throw Failure(reason: "base64") }
				let source: Source = request.pdf == true ? try Book(data) : try Picture(data)
				current = source
				return Answer(texts: source.passages.map(\.text), cells: source.passages.map(\.cells), pages: source.passages.map { [$0.page, $0.image?.width ?? 0, $0.image?.height ?? 0] }, exact: source.passages.map { $0.image == nil })
			case "people":
				return Answer(people: people(request.texts ?? []))
			case "faces":
				guard var source = current, let page = request.text.map({ source.passages[$0].page }) else { throw Failure(reason: "order") }
				let found = try faces(source.sheet(page)).map { rect in Passage(page: page, text: "", face: true) { _ in [rect] } }
				source.passages += found
				current = source
				return Answer(texts: found.map(\.text))
			case "reread":
				guard let source = current, let boxes = request.boxes else { throw Failure(reason: "order") }
				return Answer(texts: try boxes.map { box in
					let passage = source.passages[box.text]
					guard let image = passage.image else { return passage.text }
					return try reread(image, passage.rects(box.start..<box.end))
				})
			case "redact":
				guard let source = current, let boxes = request.boxes else { throw Failure(reason: "order") }
				let (data, media) = try source.redacted(boxes)
				return Answer(data: data.base64EncodedString(), media: media)
			default:
				throw Failure(reason: "operation")
			}
		} catch let failure as Failure {
			return Answer(error: failure.reason)
		} catch {
			FileHandle.standardError.write(Data("\((error as NSError).domain) \((error as NSError).code)\n".utf8))
			exit(3)
		}
	}

	static func main() {
		while let line = readLine() {
			autoreleasepool {
				guard var out = try? JSONEncoder().encode(answer(line)) else { exit(1) }
				out.append(10)
				FileHandle.standardOutput.write(out)
			}
		}
	}
}
