// PDF.js applies a Form XObject's BBox when painting, but its text
// extraction recurses into nested forms with the page ViewBox unchanged.
// PDFs that clip a full-page form down to a small snippet therefore leak the
// clipped-away text into the text layer and selection. Narrow the ViewBox to
// the transformed Form BBox before extracting text from the nested form.

export const PDFJS_WORKER_ANCHOR =
  'const q=m.get("Resources");enqueueChunk();const x=textSinkWrapper(i);v.getTextContent({stream:u,task:t,resources:q instanceof Dict?q:a,stateManager:j,includeMarkedContent:r,sink:x,seenStyles:o,viewBox:l,lang:f,disableNormalization:c,keepWhiteSpace:h,prevRefs:g})';

const PDFJS_WORKER_REPLACEMENT =
  'const q=m.get("Resources"),bb=lookupRect(m.getArray("BBox"),null);let vb=l;if(bb){const cm=j.state.ctm;let fx0=1/0,fy0=1/0,fx1=-1/0,fy1=-1/0;for(const px of[bb[0],bb[2]])for(const py of[bb[1],bb[3]]){const tx=cm[0]*px+cm[2]*py+cm[4],ty=cm[1]*px+cm[3]*py+cm[5];fx0=Math.min(fx0,tx);fy0=Math.min(fy0,ty);fx1=Math.max(fx1,tx);fy1=Math.max(fy1,ty)}vb=l?[Math.max(l[0],fx0),Math.max(l[1],fy0),Math.min(l[2],fx1),Math.min(l[3],fy1)]:[fx0,fy0,fx1,fy1]}enqueueChunk();const x=textSinkWrapper(i);v.getTextContent({stream:u,task:t,resources:q instanceof Dict?q:a,stateManager:j,includeMarkedContent:r,sink:x,seenStyles:o,viewBox:vb,lang:f,disableNormalization:c,keepWhiteSpace:h,prevRefs:g})';

/**
 * Patch the pinned PDF.js worker so text extraction honours Form XObject
 * BBox clipping. The anchor is tied to the pdfjs-dist build; if a dependency
 * upgrade changes it, fail loudly instead of silently shipping an unpatched
 * worker.
 */
export function patchPdfWorkerSource(source, version = "unknown") {
  const first = source.indexOf(PDFJS_WORKER_ANCHOR);
  const last = source.lastIndexOf(PDFJS_WORKER_ANCHOR);
  if (first === -1 || first !== last) {
    throw new Error(
      `Unsupported pdfjs-dist ${version} worker: expected exactly one Form XObject text-extraction anchor, found ${first === -1 ? 0 : 2}+`,
    );
  }
  return source.replace(PDFJS_WORKER_ANCHOR, () => PDFJS_WORKER_REPLACEMENT);
}
